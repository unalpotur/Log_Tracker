package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Match on the central clock at notification time. Agent-only alarms have a
// NULL source; a single-source window must never suppress those incidents.
// All callers bind one timestamp and alias alarms as x and sources as s.
const alarmWindow = ` FROM maintenance_windows w
 WHERE w.agent_id=coalesce(x.agent_id,s.agent_id) AND (w.source_id IS NULL OR w.source_id=x.source_id)
 AND w.stopped=0 AND ? BETWEEN w.starts AND w.ends-1`

const alarmPauseUntil = `coalesce((SELECT w.ends` + alarmWindow + `),0)`

type maintenanceWindow struct {
	ID        int64  `json:"id"`
	AgentID   int64  `json:"agentId"`
	Agent     string `json:"agent"`
	SourceID  int64  `json:"sourceId"`
	Source    string `json:"source"`
	Kind      string `json:"kind"`
	Starts    int64  `json:"starts"`
	Ends      int64  `json:"ends"`
	Note      string `json:"note"`
	CreatedBy string `json:"createdBy"`
	Stopped   int64  `json:"stopped,omitempty"`
	StoppedBy string `json:"stoppedBy,omitempty"`
}

func (s *Server) listWindows(w http.ResponseWriter, r *http.Request) {
	at := now()
	rows, err := s.db.QueryContext(r.Context(), `WITH recent AS (
 SELECT id FROM maintenance_windows WHERE stopped>0 OR ends<=?1
 ORDER BY coalesce(nullif(stopped,0),ends) DESC,id DESC LIMIT 20)
 SELECT w.id,w.agent_id,a.name,coalesce(w.source_id,0),coalesce(s.name,''),coalesce(s.kind,''),
 w.starts,w.ends,w.note,w.created_by,w.stopped,w.stopped_by
 FROM maintenance_windows w JOIN agents a ON a.id=w.agent_id LEFT JOIN sources s ON s.id=w.source_id
 WHERE (w.stopped=0 AND w.ends>?1) OR w.id IN (SELECT id FROM recent)
 ORDER BY CASE WHEN w.stopped=0 AND w.ends>?1 THEN w.starts ELSE null END ASC NULLS LAST,
 coalesce(nullif(w.stopped,0),w.ends) DESC,w.id DESC`, at)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	current, history := []maintenanceWindow{}, []maintenanceWindow{}
	for rows.Next() {
		var v maintenanceWindow
		if failed(w, rows.Scan(&v.ID, &v.AgentID, &v.Agent, &v.SourceID, &v.Source, &v.Kind, &v.Starts, &v.Ends, &v.Note, &v.CreatedBy, &v.Stopped, &v.StoppedBy)) {
			return
		}
		if v.Stopped == 0 && v.Ends > at {
			current = append(current, v)
		} else {
			history = append(history, v)
		}
	}
	if !failed(w, rows.Err()) {
		respond(w, object{"now": at, "windows": current, "history": history})
	}
}

func (s *Server) createWindow(w http.ResponseWriter, r *http.Request) {
	var input struct {
		AgentID  int64  `json:"agentId"`
		SourceID *int64 `json:"sourceId"`
		Starts   *int64 `json:"starts"`
		Minutes  int64  `json:"durationMinutes"`
		Note     string `json:"note"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !parse(w, r, &input) {
		return
	}
	// Require explicit zeroes for the broadest scope and an immediate start.
	if input.AgentID < 1 || input.SourceID == nil || *input.SourceID < 0 || input.Starts == nil || input.Minutes < 1 || input.Minutes > 7*24*60 {
		fail(w, 400, "Ajanı, kapsamı, başlangıcı ve 1 dakika ile 7 gün arasında bir süre seçin.")
		return
	}
	input.Note = strings.TrimSpace(input.Note)
	if utf8.RuneCountInString(input.Note) > 120 || strings.IndexFunc(input.Note, unicode.IsControl) >= 0 {
		fail(w, 400, "Bakım notu en fazla 120 karakter ve tek satır olmalı.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	at := now()
	starts, source := *input.Starts, *input.SourceID
	if starts == 0 {
		starts = at
	} else if starts < at || starts > at+365*day {
		fail(w, 400, "Başlangıç için önümüzdeki 365 gün içinde bir zaman seçin.")
		return
	}
	ends := starts + input.Minutes*minute
	var target string
	err = tx.QueryRow(`SELECT a.name||coalesce(' / '||s.name,'') FROM agents a
 LEFT JOIN sources s ON s.agent_id=a.id AND s.id=?1 AND s.tracked=1
 WHERE a.id=?2 AND (?1=0 OR s.id IS NOT NULL)
 AND NOT EXISTS (SELECT 1 FROM agent_state WHERE agent_id=a.id AND removed>0)`, source, input.AgentID).Scan(&target)
	if failed(w, err) {
		return
	}
	var overlaps bool
	err = tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM maintenance_windows
 WHERE agent_id=? AND stopped=0 AND ends>? AND starts<? AND (source_id IS NULL OR ?=0 OR source_id=?))`,
		input.AgentID, starts, ends, source, source).Scan(&overlaps)
	if failed(w, err) {
		return
	}
	if overlaps {
		fail(w, 409, "Bu hedef için aynı saatlerde başka bir bakım planı var.")
		return
	}
	var id int64
	err = tx.QueryRow(`INSERT INTO maintenance_windows(agent_id,source_id,starts,ends,note,created_by)
 VALUES(?,nullif(?,0),?,?,?,?) RETURNING id`, input.AgentID, source, starts, ends, input.Note, actor(r.Context()).Username).Scan(&id)
	detail := fmt.Sprintf("Başlangıç %s UTC · %d dakika", time.UnixMilli(starts).UTC().Format("02.01.2006 15:04"), input.Minutes)
	if failed(w, err) || failed(w, s.commitChange(tx, r, id, target, detail)) {
		return
	}
	respond(w, object{"id": id, "starts": starts, "ends": ends})
}

func (s *Server) stopWindow(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	id, at := number(r.PathValue("id")), now()
	var target string
	var starts, ends, stopped int64
	err = tx.QueryRow(`SELECT a.name||coalesce(' / '||s.name,''),w.starts,w.ends,w.stopped
 FROM maintenance_windows w JOIN agents a ON a.id=w.agent_id LEFT JOIN sources s ON s.id=w.source_id
 WHERE w.id=?`, id).Scan(&target, &starts, &ends, &stopped)
	if failed(w, err) {
		return
	}
	if stopped > 0 || ends <= at {
		fail(w, 409, "Bu bakım planı zaten sona erdi.")
		return
	}
	detail := "Bakım erken bitirildi"
	if starts > at {
		detail = "Planlanan bakım iptal edildi"
	}
	_, err = tx.Exec("UPDATE maintenance_windows SET stopped=?,stopped_by=? WHERE id=?", at, actor(r.Context()).Username, id)
	if failed(w, err) || failed(w, s.commitChange(tx, r, id, target, detail)) {
		return
	}
	respond(w, object{"ok": true})
}

// While paused, keep at most the opening. A short incident fully contained
// in the window needs neither an opening nor a later orphaned recovery.
// If the original opening was sent, the normal outbox queues its recovery.
func pauseDelivery(tx *sql.Tx, alarmID int64, event string, at int64) (bool, error) {
	if event == "opened" {
		return false, nil
	}
	var start sql.NullInt64
	err := tx.QueryRow(`SELECT (SELECT w.starts`+alarmWindow+`) FROM alarms x
 LEFT JOIN sources s ON s.id=x.source_id WHERE x.id=?`, at, alarmID).Scan(&start)
	if err != nil || !start.Valid {
		return false, err
	}
	if event == "reminder" {
		return true, nil
	}
	_, err = tx.Exec(`UPDATE deliveries SET state='cancelled',finished=?,error='Alarm bakım sırasında kapandı.'
 WHERE alarm_id=? AND state='pending' AND (event='reminder' OR (event='opened' AND created>=?))`, at, alarmID, start.Int64)
	return false, err
}
