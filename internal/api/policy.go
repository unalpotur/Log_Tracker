package api

import (
	"database/sql"
	"fmt"
)

const minute int64 = 60000

type policy struct {
	Threshold int  `json:"threshold"`
	Window    int  `json:"windowMinutes"`
	Repeat    int  `json:"repeatMinutes"`
	Quiet     int  `json:"quietMinutes"`
	Muted     bool `json:"muted"`
	after     int64
}

func (p policy) valid() bool {
	return p.Threshold >= 1 && p.Threshold <= 1000 && p.Window >= 1 && p.Window <= 1440 &&
		p.Repeat >= 0 && p.Repeat <= 1440 && p.Quiet >= 0 && p.Quiet <= 1440
}

func loadPolicy(tx *sql.Tx, id int64) (policy, error) {
	var p policy
	err := tx.QueryRow("SELECT threshold,window_min,repeat_min,quiet_min,muted,after_id FROM source_policies WHERE source_id=?", id).
		Scan(&p.Threshold, &p.Window, &p.Repeat, &p.Quiet, &p.Muted, &p.after)
	if err == sql.ErrNoRows {
		return policy{Threshold: 1, Window: 5}, nil
	}
	return p, err
}

func savePolicy(tx *sql.Tx, id int64, p policy) error {
	_, err := tx.Exec(`INSERT INTO source_policies(source_id,threshold,window_min,repeat_min,quiet_min,muted,after_id)
 VALUES(?,?,?,?,?,?,(SELECT COALESCE(MAX(id),0) FROM logs WHERE source_id=?))
 ON CONFLICT(source_id) DO UPDATE SET threshold=excluded.threshold, window_min=excluded.window_min,
 repeat_min=excluded.repeat_min,quiet_min=excluded.quiet_min,muted=excluded.muted,
 after_id=CASE WHEN threshold<>excluded.threshold OR window_min<>excluded.window_min THEN excluded.after_id ELSE after_id END`,
		id, p.Threshold, p.Window, p.Repeat, p.Quiet, p.Muted, id)
	if err == nil && p.Muted {
		_, err = tx.Exec(`UPDATE deliveries SET state='cancelled',finished=? WHERE state='pending'
     AND alarm_id IN (SELECT id FROM alarms WHERE source_id=?)`, now(), id)
	}
	return err
}

// Each change and its outbox records commit with the logs. A reminder or
// resolution belongs only to a destination that received the opening event.
func enqueue(tx *sql.Tx, alarmID int64, event string, count int, repeat int) error {
	t := now()
	if skip, err := pauseDelivery(tx, alarmID, event, t); err != nil || skip {
		return err
	}
	_, err := tx.Exec(`INSERT INTO deliveries(channel,revision,alarm_id,event,occurrences,created,next_at)
 SELECT c.kind,c.revision,x.id,?,?,?,? FROM notification_channels c
 JOIN notification_routing p ON p.kind=c.kind
 JOIN alarms x ON x.id=? LEFT JOIN sources s ON s.id=x.source_id
 WHERE c.enabled=1 AND `+routeMatches+`
 AND (?='opened' OR EXISTS (SELECT 1 FROM deliveries d
      WHERE d.alarm_id=? AND d.channel=c.kind AND d.revision=c.revision
      AND d.event='opened' AND d.state IN ('pending','sent')))
 AND (?<>'reminder' OR NOT EXISTS (SELECT 1 FROM deliveries d
      WHERE d.alarm_id=? AND d.channel=c.kind AND d.revision=c.revision
      AND (d.created>? OR d.state='pending')))`,
		event, count, t, t, alarmID, event, alarmID, event, alarmID, t-int64(repeat)*minute)
	return err
}

func raise(tx *sql.Tx, src int64, p policy, fp []byte, level, message string, first, last int64, delta int) error {
	var id int64
	var count int
	err := tx.QueryRow(`INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen,occurrences) VALUES(?,?,?,?,?,?,?)
 ON CONFLICT(source_id,fingerprint) WHERE resolved IS NULL DO UPDATE SET
   first_seen=min(first_seen,excluded.first_seen),last_seen=max(last_seen,excluded.last_seen),
   occurrences=occurrences+excluded.occurrences,message=excluded.message
 RETURNING id,occurrences`, src, fp, level, message, first, last, delta).Scan(&id, &count)
	if err != nil || p.Muted {
		return err
	}
	if count == delta {
		return enqueue(tx, id, "opened", count, 0)
	}
	if p.Repeat > 0 {
		return enqueue(tx, id, "reminder", count, p.Repeat)
	}
	return nil
}

// A batch may arrive in retryable fragments. Only the final cursor lets us
// evaluate the ordered, deduplicated set, including the previous window tail.
func windowAlarm(tx *sql.Tx, src, from, to, since int64, p policy) error {
	if p.Threshold < 2 {
		return nil
	}
	window := int64(p.Window) * minute
	fp := digest(fmt.Sprintf("window:%d:%d", p.Threshold, p.Window))
	var open bool
	err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM alarms WHERE source_id=? AND fingerprint=? AND resolved IS NULL)", src, fp).Scan(&open)
	if err != nil {
		return err
	}
	// The last N-1 events before the interval are enough to decide if an
	// incoming error crosses the threshold. Do not retain the full log history.
	rows, err := tx.Query(`SELECT time FROM (
 SELECT time,id FROM logs WHERE source_id=? AND level='error' AND id>? AND time>=? AND time<?
 AND NOT EXISTS (SELECT 1 FROM log_exclusions WHERE log_id=logs.id)
 ORDER BY time DESC,id DESC LIMIT ?) UNION ALL
 SELECT time FROM logs WHERE source_id=? AND level='error' AND id>? AND time>=? AND time<?
 AND NOT EXISTS (SELECT 1 FROM log_exclusions WHERE log_id=logs.id) ORDER BY time`,
		src, p.after, max(since, from-window), from, p.Threshold-1, src, p.after, from, to)
	if err != nil {
		return err
	}
	defer rows.Close()
	var first, last int64
	var delta int
	tail := make([]int64, 0, p.Threshold)
	for rows.Next() {
		var t int64
		if err = rows.Scan(&t); err != nil {
			return err
		}
		if !open {
			for len(tail) > 0 && tail[0] < t-window {
				tail = tail[1:]
			}
			tail = append(tail, t)
			if len(tail) < p.Threshold {
				continue
			}
			first = tail[0]
			delta = len(tail) - 1
			open = true
		}
		if t < from {
			continue
		}
		if first == 0 {
			first = t
		}
		last = t
		delta++
	}
	if err = rows.Err(); err != nil || delta == 0 {
		return err
	}
	msg := fmt.Sprintf("%d dakika içinde en az %d hata", p.Window, p.Threshold)
	return raise(tx, src, p, fp, "error", msg, first, last, delta)
}

func closeAlarm(tx *sql.Tx, id int64, event string) error {
	var src int64
	var count int
	var fp []byte
	err := tx.QueryRow("UPDATE alarms SET resolved=?,resolution=? WHERE id=? AND source_id IS NOT NULL AND resolved IS NULL RETURNING source_id,occurrences,fingerprint", now(), event, id).Scan(&src, &count, &fp)
	if err != nil {
		return err
	}
	p, err := loadPolicy(tx, src)
	if err != nil {
		return err
	}
	if p.Threshold > 1 && string(fp) == string(digest(fmt.Sprintf("window:%d:%d", p.Threshold, p.Window))) {
		if _, err = tx.Exec("UPDATE source_policies SET after_id=(SELECT COALESCE(MAX(id),0) FROM logs WHERE source_id=?) WHERE source_id=?", src, src); err != nil {
			return err
		}
	}
	if p.Muted {
		return nil
	}
	return enqueue(tx, id, event, count, 0)
}

// Silence is only evidence of recovery when the agent has successfully read
// through the quiet interval and caught up. An offline source cannot recover.
func recoverAlarms(tx *sql.Tx, src, since, to int64, p policy) error {
	if p.Quiet == 0 || to < now()-minute {
		return nil
	}
	rows, err := tx.Query("SELECT id FROM alarms WHERE source_id=? AND category='log' AND resolved IS NULL AND last_seen>=? AND last_seen<=?", src, since, to-int64(p.Quiet)*minute)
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
		if err = closeAlarm(tx, id, "recovered"); err != nil {
			return err
		}
	}
	return nil
}
