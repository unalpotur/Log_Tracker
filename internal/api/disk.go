package api

import (
	"database/sql"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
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

func diskFingerprint(mount string) []byte { return digest("disk_full\n" + mount) }

// Older centers had one open alarm per agent. Preserve its ID and pending
// deliveries and bind it to the original mount before any new samples arrive.
func adoptDiskIncidents(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id,message FROM alarms WHERE category='disk_full' AND resolved IS NULL
 AND NOT EXISTS(SELECT 1 FROM disk_incidents WHERE alarm_id=alarms.id)`)
	if err != nil {
		return err
	}
	type oldDisk struct {
		id    int64
		mount string
		pct   int
	}
	var parsed []oldDisk
	for rows.Next() {
		var d oldDisk
		var message string
		if err = rows.Scan(&d.id, &message); err != nil {
			rows.Close()
			return err
		}
		text := strings.TrimPrefix(message, "Disk doluluğu · ")
		i := strings.LastIndex(text, " · %")
		if i <= 0 {
			continue
		}
		d.mount = text[:i]
		pct, _, _ := strings.Cut(text[i+len(" · %"):], " · ")
		if d.pct, err = strconv.Atoi(pct); err != nil {
			continue
		}
		parsed = append(parsed, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, d := range parsed {
		// A legacy alarm's timestamp may still be its opening time.
		if _, err = tx.Exec(`UPDATE alarms SET fingerprint=?, last_seen=max(last_seen,
		 coalesce((SELECT s.last_seen FROM disk_samples s WHERE s.agent_id=alarms.agent_id AND s.mount=?),last_seen))
		 WHERE id=?`, diskFingerprint(d.mount), d.mount, d.id); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO disk_incidents VALUES(?,?,?,?)", d.id, d.mount, d.pct, d.pct); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Short gaps are not recoveries. A missing mount expires only while the
// agent is sending metrics. No recovery is sent for a discontinued mount.
func checkDisks(tx *sql.Tx, agent, at int64, disks []model.Disk) error {
	p, err := loadDisk(tx, agent)
	if err != nil || !p.Enabled {
		return err
	}
	if _, err = tx.Exec("DELETE FROM disk_samples WHERE agent_id=? AND active=0 AND last_seen<?", agent, at-2*minute); err != nil {
		return err
	}
	for _, d := range disks {
		cap := d.Used + d.Available
		if cap <= 0 {
			continue
		}
		pct := int(math.Ceil(100 * float64(d.Used) / float64(cap)))
		var started int64
		var active bool
		if pct < p.High {
			if _, err = tx.Exec("DELETE FROM disk_samples WHERE agent_id=? AND mount=? AND (active=0 OR ?<?)", agent, d.Mount, pct, p.Clear); err != nil {
				return err
			}
			if pct < p.Clear {
				var id int64
				err = tx.QueryRow(`UPDATE alarms SET resolved=?,resolution='recovered' WHERE agent_id=? AND category='disk_full'
    AND fingerprint=? AND resolved IS NULL RETURNING id`, at, agent, diskFingerprint(d.Mount)).Scan(&id)
				if err == sql.ErrNoRows {
					continue
				}
				if err != nil {
					return err
				}
				if _, err = tx.Exec("UPDATE disk_incidents SET latest_pct=? WHERE alarm_id=?", pct, id); err != nil {
					return err
				}
				if err = enqueue(tx, id, "recovered", 1, 0); err != nil {
					return err
				}
				continue
			}
			err = tx.QueryRow(`UPDATE disk_samples SET last_seen=?,pct=? WHERE agent_id=? AND mount=? AND active=1 RETURNING started,active`, at, pct, agent, d.Mount).Scan(&started, &active)
			if err == sql.ErrNoRows {
				continue
			}
		} else {
			err = tx.QueryRow(`INSERT INTO disk_samples(agent_id,mount,started,last_seen,pct,active) VALUES(?,?,?,?,?,0)
   ON CONFLICT(agent_id,mount) DO UPDATE SET last_seen=excluded.last_seen,pct=excluded.pct,
   active=(disk_samples.active OR excluded.last_seen-disk_samples.started>=?) RETURNING started,active`, agent, d.Mount, at, at, pct, int64(p.Minutes)*minute).Scan(&started, &active)
		}
		if err != nil {
			return err
		}
		if active {
			if err = recordDiskAlarm(tx, agent, d.Mount, pct, p.Minutes, started, at); err != nil {
				return err
			}
		}
	}
	const gone = `agent_id=? AND category='disk_full' AND resolved IS NULL AND last_seen<?`
	if _, err = tx.Exec(`UPDATE deliveries SET state='cancelled',finished=? WHERE state='pending' AND alarm_id IN (SELECT id FROM alarms WHERE `+gone+")", at, agent, at-day); err != nil {
		return err
	}
	if _, err = tx.Exec(`UPDATE alarms SET resolved=?,resolution='monitoring_stopped' WHERE `+gone, at, agent, at-day); err != nil {
		return err
	}
	_, err = tx.Exec("DELETE FROM disk_samples WHERE agent_id=? AND last_seen<?", agent, at-day)
	return err
}

func recordDiskAlarm(tx *sql.Tx, agent int64, mount string, pct, minutes int, started, at int64) error {
	message := fmt.Sprintf("Disk doluluğu · %s · %%%d · en az %d dk", mount, pct, minutes)
	fp := diskFingerprint(mount)
	var id int64
	err := tx.QueryRow(`UPDATE alarms SET message=?,last_seen=? WHERE agent_id=? AND category='disk_full'
 AND fingerprint=? AND resolved IS NULL RETURNING id`, message, at, agent, fp).Scan(&id)
	if err == nil {
		_, err = tx.Exec("UPDATE disk_incidents SET latest_pct=? WHERE alarm_id=?", pct, id)
		return err
	}
	if err != sql.ErrNoRows {
		return err
	}
	if err = tx.QueryRow(`INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen)
    VALUES(?,'disk_full',?,'error',?,?,?) RETURNING id`, agent, fp, message, started, at).Scan(&id); err != nil {
		return err
	}
	if _, err = tx.Exec("INSERT INTO disk_incidents VALUES(?,?,?,?)", id, mount, pct, pct); err != nil {
		return err
	}
	return enqueue(tx, id, "opened", 1, 0)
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
