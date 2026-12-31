package api

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"syscall"

	"logscope/internal/model"
)

type diskPolicy struct {
	Version int64 `json:"version"`
	Enabled bool  `json:"enabled"`
	High    int   `json:"high"`
	Clear   int   `json:"clear"`
	Minutes int   `json:"minutes"`
}

func loadDisk(tx *sql.Tx, agent int64) (diskPolicy, error) {
	p := diskPolicy{High: 90, Clear: 85, Minutes: 10}
	err := tx.QueryRow("SELECT version,enabled,high,clear_pct,minutes FROM disk_policies WHERE agent_id=?", agent).Scan(&p.Version, &p.Enabled, &p.High, &p.Clear, &p.Minutes)
	if err == sql.ErrNoRows {
		return p, nil
	}
	return p, err
}

func (s *Server) diskSettings(w http.ResponseWriter, r *http.Request) {
	agent := number(r.PathValue("id"))
	var p diskPolicy
	if !parse(w, r, &p) {
		return
	}
	if p.High < 2 || p.High > 100 || p.Clear < 1 || p.Clear >= p.High || p.Minutes < 1 || p.Minutes > 1440 {
		fail(w, 400, "Yüzdeler 1–100 arasında ve kapanış eşiği açılıştan düşük olmalı. Süre 1–1440 dakika olabilir.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if !visibleAgent(w, r, tx, agent) {
		return
	}
	old, err := loadDisk(tx, agent)
	if failed(w, err) {
		return
	}
	if old.Version != p.Version {
		fail(w, 409, "Disk ayarı değişti. Sayfayı yenileyin.")
		return
	}
	if old == p {
		respond(w, p)
		return
	}
	p.Version++
	_, err = tx.Exec(`INSERT INTO disk_policies(agent_id,version,enabled,high,clear_pct,minutes) VALUES(?,?,?,?,?,?)
 ON CONFLICT(agent_id) DO UPDATE SET version=excluded.version,enabled=excluded.enabled,high=excluded.high,clear_pct=excluded.clear_pct,minutes=excluded.minutes`, agent, p.Version, p.Enabled, p.High, p.Clear, p.Minutes)
	if failed(w, err) {
		return
	}
	// New thresholds restart pending observations. Keep open alarms until
	// a fresh measurement confirms recovery, or monitoring is disabled.
	if _, err = tx.Exec("DELETE FROM disk_samples WHERE agent_id=? AND (active=0 OR ?=0)", agent, p.Enabled); failed(w, err) {
		return
	}
	if !p.Enabled && failed(w, stopAgentHealth(tx, agent, "disk_full")) {
		return
	}
	detail := fmt.Sprintf("%s · %%%d / %%%d · %d dk", onOff(p.Enabled), p.High, p.Clear, p.Minutes)
	if !failed(w, s.commitChange(tx, r, agent, "Disk doluluğu", detail)) {
		respond(w, p)
	}
}

// Missing samples never imply recovery. A gap above two minutes restarts
// the confirmation period. Each mount must exceed the threshold on its own.
func checkDisks(tx *sql.Tx, agent, at int64, disks []model.Disk) error {
	p, err := loadDisk(tx, agent)
	if err != nil || !p.Enabled || len(disks) == 0 {
		return err
	}
	if _, err = tx.Exec("DELETE FROM disk_samples WHERE agent_id=? AND active=0 AND last_seen<?", agent, at-2*minute); err != nil {
		return err
	}
	for _, disk := range disks {
		capacity := disk.Used + disk.Available
		if capacity <= 0 {
			continue
		}
		pct := int(math.Ceil(100 * float64(disk.Used) / float64(capacity)))
		if pct < p.High {
			if _, err = tx.Exec("DELETE FROM disk_samples WHERE agent_id=? AND mount=? AND (active=0 OR ?<?)", agent, disk.Mount, pct, p.Clear); err != nil {
				return err
			}
			continue
		}
		if _, err = tx.Exec(`INSERT INTO disk_samples(agent_id,mount,started,last_seen,pct,active) VALUES(?,?,?,?,?,0)
   ON CONFLICT(agent_id,mount) DO UPDATE SET last_seen=excluded.last_seen,pct=excluded.pct,
   active=(disk_samples.active OR excluded.last_seen-disk_samples.started>=?)`, agent, disk.Mount, at, at, pct, int64(p.Minutes)*minute); err != nil {
			return err
		}
	}
	var id, started int64
	var mount string
	var pct int
	err = tx.QueryRow("SELECT mount,started,pct FROM disk_samples WHERE agent_id=? AND active=1 ORDER BY pct DESC,mount LIMIT 1", agent).Scan(&mount, &started, &pct)
	event := "opened"
	if errors.Is(err, sql.ErrNoRows) {
		event = "recovered"
		err = tx.QueryRow("UPDATE alarms SET resolved=?,resolution='recovered' WHERE agent_id=? AND category='disk_full' AND resolved IS NULL RETURNING id", at, agent).Scan(&id)
	} else if err == nil {
		message := fmt.Sprintf("Disk doluluğu · %s · %%%d · en az %d dk", mount, pct, p.Minutes)
		err = tx.QueryRow(`INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen)
    VALUES(?,'disk_full',?,'error',?,?,?)
    ON CONFLICT(agent_id,category) WHERE resolved IS NULL AND agent_id IS NOT NULL DO NOTHING RETURNING id`, agent, digest("disk_full"), message, started, at).Scan(&id)
	}
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return enqueue(tx, id, event, 1, 0)
}

type storageInfo struct {
	Database  int64  `json:"database"`
	Available uint64 `json:"available"`
	Total     uint64 `json:"total"`
}

func storage(tx *sql.Tx) *storageInfo {
	var path string
	if tx.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&path) != nil || path == "" {
		return nil
	}
	fi, err := os.Stat(path)
	var stat syscall.Statfs_t
	if err != nil || syscall.Statfs(path, &stat) != nil {
		return nil
	}
	n := fi.Size()
	if wal, err := os.Stat(path + "-wal"); err == nil {
		n += wal.Size()
	}
	return &storageInfo{Database: n, Available: stat.Bavail * uint64(stat.Bsize), Total: stat.Blocks * uint64(stat.Bsize)}
}
