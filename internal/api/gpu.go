package api

import (
	"database/sql"
	"strings"

	"logscope/internal/model"
)

// A confirmed NVML mismatch can arrive from a 12.1 agent without version
// details. Conversely an agent using a temporary library can still measure
// a card while the system driver is mismatched.
func checkGPU(tx *sql.Tx, agent, at int64, m model.Metrics) error {
	var id int64
	if m.GPUMismatch() {
		parts := []string{"NVIDIA sürüm uyuşmazlığı"}
		if d := m.GPUDriver; d != nil {
			if d.Running != "" {
				parts = append(parts, "Çalışan "+d.Running)
			}
			if d.Installed != "" {
				parts = append(parts, "Diskteki modül "+d.Installed)
			}
			if d.Library != "" {
				parts = append(parts, "NVML "+d.Library)
			}
		}
		err := tx.QueryRow(`INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen)
 SELECT ?,'gpu_driver',?,'error',?,?,?
 WHERE NOT EXISTS (SELECT 1 FROM agent_access WHERE agent_id=? AND nvidia=0)
 ON CONFLICT(agent_id,category) WHERE resolved IS NULL AND agent_id IS NOT NULL AND category!='disk_full' DO NOTHING
 RETURNING id`, agent, digest("gpu_driver"), strings.Join(parts, " · "), at, at, agent).Scan(&id)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		return enqueue(tx, id, "opened", 1, 0)
	}
	// Missing devices, a timeout, an inventory and a driver update alone are
	// not evidence that measurements recovered.
	if m.GPUStatus != "ok" {
		return nil
	}
	err := tx.QueryRow(`UPDATE alarms SET resolved=?,resolution='recovered'
 WHERE agent_id=? AND category='gpu_driver' AND resolved IS NULL RETURNING id`, at, agent).Scan(&id)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return enqueue(tx, id, "recovered", 1, 0)
}

func stopGPUHealth(tx *sql.Tx, agent int64) error { return stopAgentHealth(tx, agent, "gpu_driver") }
func stopAgentHealth(tx *sql.Tx, agent int64, category string) error {
	at := now()
	if _, err := tx.Exec(`UPDATE deliveries SET state='cancelled',finished=? WHERE state='pending'
 AND alarm_id IN (SELECT id FROM alarms WHERE agent_id=? AND category=? AND resolved IS NULL)`, at, agent, category); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE alarms SET resolved=?,resolution='monitoring_stopped'
 WHERE agent_id=? AND category=? AND resolved IS NULL`, at, agent, category)
	return err
}
