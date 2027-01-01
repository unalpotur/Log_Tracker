package api

import (
	"context"
	"database/sql"
	"log"
	"strings"
	"time"

	"logscope/internal/model"
)

const offlineAfter = minute

// A central restart is not evidence that the agents went offline. Allow a
// full heartbeat interval after startup before evaluating previous contacts.
func (s *Server) RunHealth(ctx context.Context) {
	if s.demo {
		return
	}
	timer := time.NewTimer(time.Duration(offlineAfter) * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if err := s.checkOffline(ctx, now()); err != nil && ctx.Err() == nil {
				log.Printf("Ajan sağlığı denetlenemedi: %v", err)
			}
			timer.Reset(5 * time.Second)
		}
	}
}

func (s *Server) checkOffline(ctx context.Context, at int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := openOffline(tx, at); err != nil {
		return err
	}
	return tx.Commit()
}

func openOffline(tx *sql.Tx, at int64) error {
	rows, err := tx.Query(`INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen)
 SELECT id,'agent_offline',?,'critical','Ajan çevrimdışı',last_seen+?,last_seen+?
 FROM agents WHERE last_seen>0 AND last_seen<=?
 AND NOT EXISTS(SELECT 1 FROM agent_state WHERE agent_id=agents.id AND removed>0)
 AND NOT EXISTS (SELECT 1 FROM alarms WHERE agent_id=agents.id AND category='agent_offline' AND resolved IS NULL)
 RETURNING id`, digest("agent_offline"), offlineAfter, offlineAfter, at-offlineAfter)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		if err = enqueue(tx, id, "opened", 1, 0); err != nil {
			return err
		}
	}
	return nil
}

// Both valid batches and inventories prove connectivity. A slow collection
// cycle can contain many batches between two complete inventories.
func recordContact(tx *sql.Tx, agent, at int64) error {
	if _, err := tx.Exec("UPDATE agents SET last_seen=? WHERE id=?", at, agent); err != nil {
		return err
	}
	var alarm int64
	err := tx.QueryRow(`UPDATE alarms SET resolved=?,resolution='recovered'
 WHERE agent_id=? AND category='agent_offline' AND resolved IS NULL RETURNING id`, at, agent).Scan(&alarm)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return enqueue(tx, alarm, "recovered", 1, 0)
}

type observation struct {
	id, pending, alarm int64
	kind, state        string
	present, muted     bool
}

// Only a known running state proves recovery. In particular the service
// collector reports systemd SUB, where active (exited) is normal for oneshots.
func (o observation) status(issue string) (healthy bool, problem string) {
	// Missing entries and inactive unit files are unreliable when systemctl
	// fails. A Docker-only error does not invalidate the service inventory.
	incomplete := issue != "" && !(o.kind == "service" && strings.HasPrefix(issue, model.DockerInventoryIssue))
	if o.kind == "file" {
		if !o.present {
			return false, "Dosya izin listesinde bulunamadı"
		}
		if o.state == "running" {
			return true, ""
		}
		return false, "Log dosyası okunamıyor"
	}
	if !o.present {
		if incomplete {
			return false, ""
		}
		if o.kind == "service" {
			return false, "Servis envanterde bulunamadı"
		}
		return false, "Docker konteyneri envanterde bulunamadı"
	}
	if o.kind == "service" {
		switch o.state {
		case "running", "active", "exited":
			return true, ""
		case "inactive":
			if incomplete {
				return false, ""
			}
			fallthrough
		case "dead", "stopped", "failed", "auto-restart":
			return false, "Servis durdu (" + o.state + ")"
		}
	} else {
		switch o.state {
		case "running":
			return true, ""
		case "exited", "dead", "stopped", "restarting", "paused", "created", "removing":
			return false, "Docker konteyneri çalışmıyor (" + o.state + ")"
		}
	}
	return false, ""
}

func checkSources(tx *sql.Tx, agent, at int64, issue string, deferred map[int64]bool) error {
	rows, err := tx.Query(`SELECT s.id,s.kind,s.state,s.present,coalesce(h.down_since,0),coalesce(x.id,0),coalesce(p.muted,0)
 FROM sources s LEFT JOIN source_health h ON h.source_id=s.id
 LEFT JOIN source_policies p ON p.source_id=s.id
 LEFT JOIN alarms x ON x.source_id=s.id AND x.category!='log' AND x.resolved IS NULL
 WHERE s.agent_id=? AND s.kind!='kubernetes' AND s.tracked=1 AND coalesce(h.enabled,1)=1
 AND (s.kind!='docker' OR NOT EXISTS(SELECT 1 FROM agent_access p WHERE p.agent_id=s.agent_id AND p.docker=0))`, agent)
	if err != nil {
		return err
	}
	defer rows.Close()
	var tracked []observation
	for rows.Next() {
		var o observation
		if err = rows.Scan(&o.id, &o.kind, &o.state, &o.present, &o.pending, &o.alarm, &o.muted); err != nil {
			return err
		}
		tracked = append(tracked, o)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, o := range tracked {
		if deferred[o.id] {
			continue
		}
		if err = o.apply(tx, at, issue); err != nil {
			return err
		}
	}
	return nil
}

func (o observation) apply(tx *sql.Tx, at int64, issue string) error {
	healthy, problem := o.status(issue)
	if o.alarm != 0 {
		if healthy {
			return closeAlarm(tx, o.alarm, "recovered")
		}
		return nil
	}
	if problem == "" && o.pending == 0 {
		return nil
	}
	// Two consecutive unhealthy inventories prevent a short restart or
	// a partial snapshot from creating a stream of notifications.
	pending := int64(0)
	if problem != "" && (o.pending == 0 || at-o.pending >= offlineAfter) {
		pending = at
	}
	if _, err := tx.Exec(`INSERT INTO source_health(source_id,down_since) VALUES(?,?)
 ON CONFLICT(source_id) DO UPDATE SET down_since=excluded.down_since`, o.id, pending); err != nil {
		return err
	}
	if pending != 0 || problem == "" {
		return nil
	}
	category := "service_down"
	if o.kind == "docker" {
		category = "container_down"
	}
	var id int64
	err := tx.QueryRow(`INSERT INTO alarms(source_id,category,fingerprint,severity,message,first_seen,last_seen)
 VALUES(?,?,?,'error',?,?,?) RETURNING id`, o.id, category, digest(category), problem, o.pending, at).Scan(&id)
	if err != nil || o.muted {
		return err
	}
	return enqueue(tx, id, "opened", 1, 0)
}

// Disabling a check ends monitoring, not the actual outage. Keep its history
// and cancel queued messages without sending a misleading recovery.
func stopSourceHealth(tx *sql.Tx, src int64) error {
	if _, err := tx.Exec("DELETE FROM kube_health WHERE source_id=?", src); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE deliveries SET state='cancelled',finished=? WHERE state='pending' AND alarm_id IN
    (SELECT id FROM alarms WHERE source_id=? AND category!='log' AND resolved IS NULL)`, now(), src); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE source_health SET down_since=0 WHERE source_id=?", src); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE alarms SET resolved=?,resolution='monitoring_stopped'
    WHERE source_id=? AND category!='log' AND resolved IS NULL`, now(), src)
	return err
}
