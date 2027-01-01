package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"time"
)

const purgeLimit = 500

// Always recheck the immutable archive identity before deleting a batch.
// This query starts with the small pending set, not the agent's entire history.
func purgeAllowed(tx *sql.Tx, id int64, name string, removed int64) (match, pending bool, err error) {
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM agents a JOIN agent_state st ON st.agent_id=a.id
 WHERE a.id=?1 AND a.name=?2 COLLATE BINARY AND st.removed=?3 AND st.removed>0),
 EXISTS(SELECT 1 FROM agent_jobs WHERE agent_id=?1 AND finished=0)
 OR EXISTS(SELECT 1 FROM deliveries d INDEXED BY unfinished_deliveries
 CROSS JOIN alarms x LEFT JOIN sources s ON s.id=x.source_id
 WHERE (d.state='pending' OR d.finished IS NULL) AND x.id=d.alarm_id AND coalesce(x.agent_id,s.agent_id)=?1)`, id, name, removed).Scan(&match, &pending)
	return
}

// Stop at either limit. The first record always fits, even for a historical
// import with an unusually large message. Do not materialize message bodies.
func purgeLogs(tx *sql.Tx, id int64) ([]int64, bool, error) {
	rows, err := tx.Query(`SELECT id,octet_length(message) FROM logs INDEXED BY logs_source WHERE source_id IN `+archivedSources+` LIMIT ?2`, id, purgeLimit+1)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var ids []int64
	var size int64
	for rows.Next() {
		var key, n int64
		if err = rows.Scan(&key, &n); err != nil {
			return nil, false, err
		}
		if len(ids) == purgeLimit || (len(ids) > 0 && size+n > 8<<20) {
			return ids, true, nil
		}
		ids = append(ids, key)
		size += n
	}
	return ids, false, rows.Err()
}

func largeArchive(tx *sql.Tx, id int64) (bool, error) {
	_, large, err := purgeLogs(tx, id)
	if err != nil || large {
		return large, err
	}
	_, many, err := purgeAlarms(tx, id)
	return many, err
}

// Reuse exactly the same bounded set for deliveries and their alarms. Sorting
// the full history by ID for every batch would starve unrelated writers.
func purgeAlarms(tx *sql.Tx, id int64) (string, bool, error) {
	var ids string
	var many bool
	err := tx.QueryRow(`SELECT json_group_array(id),count(*)>?2 FROM (SELECT id FROM alarms WHERE `+archivedAlarms+` LIMIT ?3)`, id, purgeLimit, purgeLimit+1).Scan(&ids, &many)
	if err != nil {
		return "", false, err
	}
	if many {
		var selected []int64
		if err = json.Unmarshal([]byte(ids), &selected); err != nil {
			return "", false, err
		}
		buf, err := json.Marshal(selected[:purgeLimit])
		return string(buf), true, err
	}
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM deliveries WHERE alarm_id IN (SELECT value FROM json_each(?)) LIMIT 1 OFFSET ?)`, ids, purgeLimit).Scan(&many)
	return ids, many, err
}

// Only a worker consumes the queue. Work is durable even if the requesting
// browser disconnects. The last transaction retires the job and its audit ID.
func (s *Server) purgeStep(ctx context.Context) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id, removed, auditID int64
	var name string
	err = tx.QueryRow("SELECT agent_id,archive_name,removed,audit_id FROM archive_purges WHERE retry_at<=? ORDER BY audit_id LIMIT 1", now()).Scan(&id, &name, &removed, &auditID)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	match, pending, err := purgeAllowed(tx, id, name, removed)
	if err != nil {
		return id, err
	}
	if !match || pending {
		return id, errors.New("arşiv kimliği veya bekleyen işlemler yeniden kontrol edilmeli")
	}
	ids, _, err := purgeLogs(tx, id)
	if err != nil {
		return id, err
	}
	if len(ids) > 0 {
		data, err := json.Marshal(ids)
		if err != nil {
			return id, err
		}
		if _, err = tx.Exec("UPDATE archive_settings SET log_floor=max(log_floor,coalesce((SELECT max(id) FROM logs),0)) WHERE id=1"); err != nil {
			return id, err
		}
		if _, err = tx.Exec("DELETE FROM logs WHERE id IN (SELECT value FROM json_each(?))", string(data)); err != nil {
			return id, err
		}
		if _, err = tx.Exec("UPDATE archive_purges SET deleted=deleted+?,retry_at=0 WHERE agent_id=?", len(ids), id); err != nil {
			return id, err
		}
		return id, tx.Commit()
	}

	alarms, more, err := purgeAlarms(tx, id)
	if err != nil {
		return id, err
	}
	res, err := tx.Exec(`DELETE FROM deliveries WHERE id IN (SELECT id FROM deliveries
 WHERE alarm_id IN (SELECT value FROM json_each(?)) LIMIT ?)`, alarms, purgeLimit)
	if err != nil {
		return id, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return id, err
	}
	if n < purgeLimit {
		if _, err = tx.Exec("DELETE FROM alarms WHERE id IN (SELECT value FROM json_each(?))", alarms); err != nil {
			return id, err
		}
	}
	if more || n == purgeLimit {
		if _, err = tx.Exec("UPDATE archive_purges SET retry_at=0 WHERE agent_id=?", id); err != nil {
			return id, err
		}
		return id, tx.Commit()
	}
	if err = finishArchive(tx, id); err != nil {
		return id, err
	}
	res, err = tx.Exec(`UPDATE audit_events SET outcome='success',detail='Ajan arşivi kalıcı olarak silindi',finished=?,status=200
 WHERE id=? AND outcome='running' AND action='protection.purge' AND target_id=?`, now(), auditID, id)
	if err != nil {
		return id, err
	}
	if n, err = res.RowsAffected(); err != nil || n != 1 {
		return id, errors.New("silme denetim kaydı tamamlanamadı")
	}
	return id, tx.Commit()
}

func (s *Server) RunPurges(ctx context.Context) {
	if s.demo {
		return
	}
	for ctx.Err() == nil {
		id, err := s.purgeStep(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			log.Printf("Arşiv silme ertelendi (ajan %d): %v", id, err)
			if id != 0 {
				if _, e := s.db.ExecContext(ctx, "UPDATE archive_purges SET retry_at=? WHERE agent_id=?", now()+minute, id); e == nil {
					continue
				}
			}
		} else if id != 0 {
			s.wakeStreams()
			continue
		}
		select {
		case <-s.purgeWake:
		case <-time.After(time.Minute):
		case <-ctx.Done():
			return
		}
	}
}
