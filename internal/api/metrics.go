package api

import (
	"database/sql"
	"encoding/json"
	"net/http"

	"logscope/internal/model"
)

type metricSample struct {
	At             int64 `json:"at"`
	GPUMaintenance bool  `json:"gpuMaintenance,omitempty"`
	model.Metrics
}

func saveMetrics(tx *sql.Tx, agent, at int64, m model.Metrics) error {
	if m.Disks == nil {
		m.Disks = []model.Disk{}
	}
	if m.GPUs == nil {
		m.GPUs = []model.GPU{}
	}
	payload, err := json.Marshal(metricSample{At: at, Metrics: m, GPUMaintenance: m.GPUMismatch()})
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO agent_metrics(agent_id,bucket,payload) VALUES (?,?,?)
 ON CONFLICT(agent_id,bucket) DO UPDATE SET payload=excluded.payload`, agent, at/minute, string(payload))
	return err
}

// Metrics must not count as inventory heartbeats or resolve an outage when
// the inventory loop has stopped. Use server time even on skewed hosts.
func (s *Server) ingestMetrics(w http.ResponseWriter, r *http.Request) {
	agent := s.agentID(w, r)
	if agent == 0 {
		return
	}
	var m model.Metrics
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if !parse(w, r, &m) {
		return
	}
	if !m.Valid() {
		fail(w, 400, "Geçersiz sistem ölçümü.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if !validAgentTx(w, r, tx, agent) {
		return
	}
	at := now()
	if failed(w, saveMetrics(tx, agent, at, m)) || failed(w, checkGPU(tx, agent, at, m)) || failed(w, checkDisks(tx, agent, at, m.Disks)) {
		return
	}
	_, err = tx.Exec("DELETE FROM agent_metrics WHERE bucket<?", at/minute-1440)
	if !failed(w, err) && !failed(w, tx.Commit()) {
		respond(w, object{"ok": true})
	}
}

func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	id := number(r.PathValue("id"))
	hours, step := int64(1), int64(1)
	switch r.URL.Query().Get("hours") {
	case "", "1":
	case "6":
		hours, step = 6, 5
	case "24":
		hours, step = 24, 15
	default:
		fail(w, 400, "Ölçüm aralığı 1, 6 veya 24 saat olmalı.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if !visibleAgent(w, r, tx, id) {
		return
	}
	policy, err := loadDisk(tx, id)
	if failed(w, err) {
		return
	}
	end := now()
	start := end - hours*hour
	// Select one complete sample per interval, never mix devices from
	// independent samples or fabricate zeroes during an outage.
	rows, err := tx.Query(`SELECT payload FROM agent_metrics WHERE agent_id=? AND bucket IN (
 SELECT max(bucket) FROM agent_metrics WHERE agent_id=? AND bucket BETWEEN ? AND ?
 AND (bucket>? OR json_extract(payload,'$.at')>=?) GROUP BY bucket/?
 ) ORDER BY bucket`, id, id, start/minute, end/minute, start/minute, start, step)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	samples := []json.RawMessage{}
	for rows.Next() {
		var data string
		if failed(w, rows.Scan(&data)) {
			return
		}
		samples = append(samples, json.RawMessage(data))
	}
	if !failed(w, rows.Err()) && !failed(w, tx.Commit()) {
		respond(w, object{"diskPolicy": policy, "agentId": id, "start": start, "end": end, "interval": step * minute, "samples": samples})
	}
}
