package api

import (
	"database/sql"
	"net/http"
	"strings"
)

const hour = int64(3600000)

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	// Use one read transaction for mutually consistent machine, alarm and chart counts.
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	end := now() + 1
	hours := number(r.URL.Query().Get("hours"))
	if hours != 1 && hours != 6 && hours != 24 && hours != 168 {
		hours = 24
	}
	start := end - hours*hour
	rows, err := tx.Query(`SELECT a.id,a.name,a.host,a.ip,a.last_seen,a.issue,
      count(CASE WHEN present=1 AND kind='service' THEN 1 END),
      count(CASE WHEN present=1 AND kind='docker' THEN 1 END),
      count(CASE WHEN tracked=1 THEN 1 END),
      count(CASE WHEN tracked=1 AND (present=0 OR s.issue!='') THEN 1 END),
      (SELECT count(*) FROM alarms x JOIN sources y ON x.source_id=y.id WHERE y.agent_id=a.id AND x.resolved IS NULL)
      FROM agents a LEFT JOIN sources s ON a.id=s.agent_id GROUP BY a.id ORDER BY a.name COLLATE NOCASE`)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	agents := []object{}
	var open int64
	for rows.Next() {
		var id, last, services, dockers, tracked, issues, alarms int64
		var name, host, ip, issue string
		if failed(w, rows.Scan(&id, &name, &host, &ip, &last, &issue, &services, &dockers, &tracked, &issues, &alarms)) {
			return
		}
		agents = append(agents, object{"id": id, "name": name, "host": host, "ip": ip, "lastSeen": last, "issue": issue, "services": services,
			"dockers": dockers, "tracked": tracked, "issues": issues, "alarms": alarms, "online": last > 0 && end-last < 60000})
		open += alarms
	}
	if failed(w, rows.Err()) {
		return
	}
	type bucket struct {
		Total    int64 `json:"total"`
		Errors   int64 `json:"errors"`
		Warnings int64 `json:"warnings"`
	}
	bins := make([]bucket, 96)
	series, err := tx.Query(`SELECT (time-?)/? AS slot,count(*),sum(level IN ('critical','error')),sum(level='warning')
        FROM logs WHERE time>=? AND time<? GROUP BY slot`, start, (end-start)/int64(len(bins)), start, end)
	if failed(w, err) {
		return
	}
	defer series.Close()
	for series.Next() {
		var idx int
		var b bucket
		if failed(w, series.Scan(&idx, &b.Total, &b.Errors, &b.Warnings)) {
			return
		}
		bins[idx] = b
	}
	if failed(w, series.Err()) {
		return
	}
	top, err := readAlarms(tx, " AND x.resolved IS NULL ORDER BY x.last_seen DESC, x.id DESC LIMIT 4")
	if failed(w, err) || failed(w, tx.Commit()) {
		return
	}
	respond(w, object{"agents": agents, "buckets": bins, "start": start, "end": end, "alarms": top, "open": open, "demo": s.demo, "installURL": s.publicURL})
}

func filter(r *http.Request) (string, []any) {
	q := r.URL.Query()
	clause := ""
	var args []any
	for _, f := range [][2]string{{"agent", "a.id=?"}, {"source", "s.id=?"}, {"before", "x.id<?"}, {"from", "x.time>=?"}, {"to", "x.time<?"}} {
		if v := number(q.Get(f[0])); v > 0 && (!strings.HasPrefix(f[1], "x.time") || r.URL.Path == "/api/v1/logs") {
			clause += " AND " + f[1]
			args = append(args, v)
		}
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		clause += " AND instr(lower(x.message),lower(?))>0"
		args = append(args, v)
	}
	return clause, args
}
func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	where, args := filter(r)
	if level := r.URL.Query().Get("level"); level != "" {
		where += " AND x.level=?"
		args = append(args, level)
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT x.id,x.time,x.level,x.message,s.id,s.name,s.kind,a.id,a.name
    FROM logs x JOIN sources s ON x.source_id=s.id JOIN agents a ON s.agent_id=a.id WHERE 1=1 `+where+" ORDER BY x.id DESC LIMIT 101", args...)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	results := []object{}
	for rows.Next() {
		var id, t, src, aid int64
		var level, msg, sourceName, kind, agent string
		if failed(w, rows.Scan(&id, &t, &level, &msg, &src, &sourceName, &kind, &aid, &agent)) {
			return
		}
		results = append(results, object{"id": id, "time": t, "level": level, "message": msg, "sourceId": src, "source": sourceName, "kind": kind, "agentId": aid, "agent": agent})
	}
	if !failed(w, rows.Err()) {
		page(w, results)
	}
}

func page(w http.ResponseWriter, rows []object) {
	respond(w, object{"rows": rows[:min(len(rows), 100)], "more": len(rows) > 100})
}
func readAlarms(tx *sql.Tx, clause string, args ...any) ([]object, error) {
	rows, err := tx.Query(`SELECT x.id,x.first_seen,x.last_seen,x.severity,x.occurrences,x.message,x.resolved,s.id,s.name,s.kind,a.id,a.name
        FROM alarms x JOIN sources s ON x.source_id=s.id JOIN agents a ON s.agent_id=a.id WHERE 1=1 `+clause, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	alarms := []object{}
	for rows.Next() {
		var id, first, last, count, src, aid int64
		var severity, msg, sourceName, kind, agent string
		var resolved *int64
		if err := rows.Scan(&id, &first, &last, &severity, &count, &msg, &resolved, &src, &sourceName, &kind, &aid, &agent); err != nil {
			return nil, err
		}
		alarms = append(alarms, object{"id": id, "first": first, "last": last, "level": severity, "count": count, "message": msg,
			"resolved": resolved, "sourceId": src, "source": sourceName, "kind": kind, "agentId": aid, "agent": agent})
	}
	return alarms, rows.Err()
}
func (s *Server) alarms(w http.ResponseWriter, r *http.Request) {
	where, args := filter(r)
	switch r.URL.Query().Get("state") {
	case "all":
	case "closed":
		where += " AND x.resolved IS NOT NULL"
	default:
		where += " AND x.resolved IS NULL"
	}
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	alarms, err := readAlarms(tx, where+" ORDER BY x.id DESC LIMIT 101", args...)
	if !failed(w, err) {
		page(w, alarms)
	}
}
func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if failed(w, closeAlarm(tx, number(r.PathValue("id")), "resolved")) || failed(w, tx.Commit()) {
		return
	}
	respond(w, object{"ok": true})
}
