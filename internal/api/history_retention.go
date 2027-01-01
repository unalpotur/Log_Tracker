package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
)

type historyPolicy struct {
	Version      int64 `json:"version"`
	AlarmDays    int   `json:"alarmDays"`
	DeliveryDays int   `json:"deliveryDays"`
	AuditDays    int   `json:"auditDays"`
}
type retiredAgent struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Removed  int64  `json:"removed"`
	Purging  bool   `json:"purging,omitempty"`
	Deleted  int64  `json:"deleted,omitempty"`
	Retrying bool   `json:"retrying,omitempty"`
}

func loadHistory(tx *sql.Tx) (historyPolicy, error) {
	var p historyPolicy
	err := tx.QueryRow("SELECT version,alarm_days,delivery_days,audit_days FROM history_settings WHERE id=1").Scan(&p.Version, &p.AlarmDays, &p.DeliveryDays, &p.AuditDays)
	return p, err
}

func loadRetired(tx *sql.Tx) ([]retiredAgent, error) {
	rows, err := tx.Query(`SELECT a.id,a.name,s.removed,p.agent_id IS NOT NULL,coalesce(p.deleted,0),coalesce(p.retry_at>0,0)
 FROM agents a JOIN agent_state s ON s.agent_id=a.id LEFT JOIN archive_purges p ON p.agent_id=a.id
 WHERE s.removed>0 ORDER BY s.removed DESC,a.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []retiredAgent{}
	for rows.Next() {
		var a retiredAgent
		if err = rows.Scan(&a.ID, &a.Name, &a.Removed, &a.Purging, &a.Deleted, &a.Retrying); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

func (s *Server) saveHistory(w http.ResponseWriter, r *http.Request) {
	var in struct {
		historyPolicy
		Confirm bool `json:"confirm"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if !parse(w, r, &in) {
		return
	}
	if !in.Confirm || min(in.AlarmDays, in.DeliveryDays, in.AuditDays) < 0 || max(in.AlarmDays, in.DeliveryDays, in.AuditDays) > 3650 {
		fail(w, 400, "Her süreyi 0–3650 gün arasında belirtin ve temizliği onaylayın.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	err = tx.QueryRow("UPDATE history_settings SET version=version+1,alarm_days=?,delivery_days=?,audit_days=? WHERE id=1 AND version=? RETURNING version", in.AlarmDays, in.DeliveryDays, in.AuditDays, in.Version).Scan(&in.Version)
	if err == sql.ErrNoRows {
		fail(w, 409, "Saklama süreleri değişti. Sayfayı yenileyin.")
		return
	}
	if failed(w, err) {
		return
	}
	if !failed(w, s.commitChange(tx, r, 0, "Geçmiş", fmt.Sprintf("Gün sayısı · Alarm %d · Teslim %d · Denetim %d", in.AlarmDays, in.DeliveryDays, in.AuditDays))) {
		respond(w, in.historyPolicy)
	}
}

// Keep delivery history for all open alarms. Reminders and resolutions
// depend on the original delivery even when that delivery was already sent.
func (s *Server) expireHistory(ctx context.Context, at int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := loadHistory(tx)
	if err != nil {
		return err
	}
	cutoff := func(days int) int64 { return at - int64(days)*day }
	if p.DeliveryDays > 0 {
		_, err = tx.Exec(`DELETE FROM deliveries WHERE id IN (
 SELECT d.id FROM deliveries d LEFT JOIN alarms a ON a.id=d.alarm_id
 WHERE d.finished<? AND d.state!='pending' AND (d.alarm_id IS NULL OR a.resolved IS NOT NULL)
 ORDER BY d.finished LIMIT ?)`, cutoff(p.DeliveryDays), cleanupLimit)
		if err != nil {
			return err
		}
	}
	if p.AlarmDays > 0 {
		// Finished deliveries have their own lifetime and contain no log text.
		// Detach only those belonging to this exact, ordered batch.
		const old = `(SELECT a.id FROM alarms a WHERE a.resolved<?
 AND NOT EXISTS(SELECT 1 FROM kube_health k WHERE k.alarm_id=a.id)
 AND NOT EXISTS(SELECT 1 FROM deliveries d WHERE d.alarm_id=a.id AND (d.state='pending' OR d.finished IS NULL))
 ORDER BY a.resolved,a.id LIMIT ?)`
		if _, err = tx.Exec("UPDATE deliveries SET alarm_id=NULL WHERE alarm_id IN "+old, cutoff(p.AlarmDays), cleanupLimit); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM alarms WHERE id IN "+old, cutoff(p.AlarmDays), cleanupLimit); err != nil {
			return err
		}
	}
	if p.AuditDays > 0 {
		if _, err = tx.Exec(`DELETE FROM audit_events WHERE id IN (SELECT id FROM audit_events WHERE at<? AND finished<? AND outcome!='running' ORDER BY at LIMIT ?)`, cutoff(p.AuditDays), cutoff(p.AuditDays), cleanupLimit); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const archivedSources = `(SELECT id FROM sources WHERE agent_id=?1)`
const archivedAlarms = `agent_id=?1 OR source_id IN ` + archivedSources

// The removed timestamp, archived name and immutable ID all have to match.
// Small archives finish inline. A larger purge is committed with its audit record.
// No machine is contacted. Audit history has its own independent lifetime.
func (s *Server) purge(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID          int64  `json:"id"`
		ConfirmName string `json:"confirmName"`
		Removed     int64  `json:"removed"`
		Confirm     bool   `json:"confirm"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	if !parse(w, r, &in) {
		return
	}
	if !in.Confirm || in.ID <= 0 || in.ConfirmName == "" || in.Removed <= 0 {
		fail(w, 400, "Çıkarılan ajanın tam arşiv adını girin ve kalıcı silmeyi onaylayın.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	match, pending, err := purgeAllowed(tx, in.ID, in.ConfirmName, in.Removed)
	if failed(w, err) {
		return
	}
	if !match {
		fail(w, 409, "Ajan arşivi veya onay adı eşleşmiyor.")
		return
	}
	if pending {
		fail(w, 409, "Ajan için bekleyen bakım veya bildirim var. Tamamlanmasını bekleyin.")
		return
	}

	var queued bool
	if failed(w, tx.QueryRow("SELECT EXISTS(SELECT 1 FROM archive_purges WHERE agent_id=?)", in.ID).Scan(&queued)) {
		return
	}
	if queued {
		fail(w, 409, "Bu arşiv için silme işlemi zaten sürüyor.")
		return
	}
	large, err := largeArchive(tx, in.ID)
	if failed(w, err) {
		return
	}
	label := fmt.Sprintf("Ajan #%d", in.ID)
	if large {
		e := changeEvent(r, in.ID, label, "Kalıcı arşiv silme işlemi sürüyor")
		e.Outcome = "running"
		auditID, err := e.insert(tx)
		if failed(w, err) {
			return
		}
		_, err = tx.Exec("INSERT INTO archive_purges(agent_id,archive_name,removed,audit_id) VALUES(?,?,?,?)", in.ID, in.ConfirmName, in.Removed, auditID)
		if failed(w, err) || failed(w, tx.Commit()) {
			return
		}
		select {
		case s.purgeWake <- struct{}{}:
		default:
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		respond(w, object{"queued": true})
		return
	}
	if failed(w, finishArchive(tx, in.ID)) {
		return
	}
	if !failed(w, s.commitChange(tx, r, in.ID, label, "Ajan arşivi kalıcı olarak silindi")) {
		s.wakeStreams()
		respond(w, object{"deleted": true})
	}
}

func finishArchive(tx *sql.Tx, id int64) error {
	if _, err := tx.Exec(`UPDATE archive_settings SET log_floor=max(log_floor,coalesce((SELECT max(id) FROM logs),0)) WHERE id=1`); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM logs WHERE source_id IN "+archivedSources, id); err != nil {
		return err
	}
	for _, q := range []string{
		`UPDATE history_settings SET agent_floor=max(agent_floor,?1),source_floor=max(source_floor,
 coalesce((SELECT max(id) FROM sources WHERE agent_id=?1),0),
 coalesce((SELECT max(retired_id) FROM docker_replacements WHERE source_id IN ` + archivedSources + `),0)) WHERE id=1`,
		`UPDATE notification_routing SET version=version+1 WHERE kind IN (SELECT kind FROM notification_routes WHERE agent_id=?1)`,
		`UPDATE access_state SET version=version+1 WHERE EXISTS(SELECT 1 FROM customer_agents WHERE agent_id=?1)`,
		`DELETE FROM maintenance_windows WHERE agent_id=?1`,
		`DELETE FROM agent_key_changes WHERE agent_id=?1`,
		`DELETE FROM agent_jobs WHERE agent_id=?1`,
		`DELETE FROM agent_metrics WHERE agent_id=?1`,
		`DELETE FROM kube_health WHERE source_id IN ` + archivedSources,
		`DELETE FROM deliveries WHERE alarm_id IN (SELECT id FROM alarms WHERE ` + archivedAlarms + `)`,
		`DELETE FROM alarms WHERE ` + archivedAlarms,
		`DELETE FROM source_rules WHERE source_id IN ` + archivedSources,
		`DELETE FROM source_health WHERE source_id IN ` + archivedSources,
		`DELETE FROM source_policies WHERE source_id IN ` + archivedSources,
		`DELETE FROM docker_replacements WHERE source_id IN ` + archivedSources,
		`DELETE FROM sources WHERE agent_id=?1`,
		`DELETE FROM agents WHERE id=?1`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return nil
}
