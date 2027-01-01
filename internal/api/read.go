package api

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"logscope/internal/snapshot"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"logscope/internal/logtext"
	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("log_fold", 1, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		value, _ := args[0].(string)
		return logtext.Fold(value), nil
	})
}

const hour = int64(3600000)

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	// Use one read transaction for mutually consistent machine, alarm and chart counts.
	tx, err := s.readers.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	u := actor(r.Context())
	scope := agentScope(r.Context(), "a.id")
	at := now()
	end := at + 1
	hours := number(r.URL.Query().Get("hours"))
	if hours != 1 && hours != 6 && hours != 24 && hours != 168 {
		hours = 24
	}
	start := end - hours*hour
	rows, err := tx.Query(`WITH active AS (
      SELECT coalesce(x.agent_id,y.agent_id) AS machine, count(*) AS total, sum(x.category!='log') AS health
      FROM alarms x LEFT JOIN sources y ON y.id=x.source_id WHERE x.resolved IS NULL GROUP BY machine)
      SELECT a.id,a.name,a.host,a.ip,a.last_seen,a.issue,coalesce(g.name,''),
      coalesce((SELECT removed FROM agent_state WHERE agent_id=a.id),0),p.docker,
      count(CASE WHEN present=1 AND kind='service' THEN 1 END),
      count(CASE WHEN present=1 AND kind='docker' THEN 1 END),
      count(CASE WHEN present=1 AND kind='kubernetes' THEN 1 END),
      count(CASE WHEN tracked=1 THEN 1 END),
      count(CASE WHEN tracked=1 AND (present=0 OR s.issue!='') AND (s.kind!='docker' OR coalesce(p.docker,1)=1) THEN 1 END),
      coalesce(active.total,0),coalesce(active.health,0),
      coalesce((SELECT ends FROM maintenance_windows w
       WHERE w.agent_id=a.id AND w.source_id IS NULL AND w.stopped=0 AND ? BETWEEN w.starts AND w.ends-1),0),
      coalesce((SELECT inventory FROM kube_clusters WHERE agent_id=a.id),'null'),
      coalesce((SELECT status FROM agent_queues WHERE agent_id=a.id),'null'),
      coalesce((SELECT payload FROM agent_metrics WHERE agent_id=a.id AND bucket>=? ORDER BY bucket DESC LIMIT 1),'null')
      FROM agents a LEFT JOIN sources s ON a.id=s.agent_id LEFT JOIN active ON active.machine=a.id
      LEFT JOIN agent_access p ON p.agent_id=a.id
      LEFT JOIN customer_agents ca ON ca.agent_id=a.id LEFT JOIN customer_groups g ON g.id=ca.group_id
      WHERE 1=1 `+scope+` GROUP BY a.id ORDER BY a.name COLLATE NOCASE`, at, at/minute-1440)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	agents := []object{}
	var open, healthOpen int64
	for rows.Next() {
		var id, last, removed, services, dockers, kubernetes, tracked, issues, alarms, health, pauseUntil int64
		var name, host, ip, issue, sample, group, queue, cluster string
		var dockerEnabled *bool
		if failed(w, rows.Scan(&id, &name, &host, &ip, &last, &issue, &group, &removed, &dockerEnabled, &services, &dockers, &kubernetes, &tracked, &issues, &alarms, &health, &pauseUntil, &cluster, &queue, &sample)) {
			return
		}
		agents = append(agents, object{"id": id, "pauseUntil": pauseUntil, "name": name, "host": host, "ip": ip, "group": group, "lastSeen": last, "issue": issue, "services": services, "dockerEnabled": dockerEnabled,
			"dockers": dockers, "kubernetes": kubernetes, "tracked": tracked, "issues": issues, "alarms": alarms, "healthOpen": health, "cluster": json.RawMessage(cluster), "queue": json.RawMessage(queue), "metrics": json.RawMessage(sample), "removedAt": removed, "online": removed == 0 && last > 0 && at-last < offlineAfter})
		open += alarms
		healthOpen += health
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
        FROM logs WHERE time>=? AND time<? `+logScope(r.Context())+` GROUP BY slot`, start, (end-start)/int64(len(bins)), start, end)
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
	top, err := readAlarms(tx, scope+" AND x.resolved IS NULL ORDER BY x.last_seen DESC, x.id DESC LIMIT 4")
	var center object
	if err == nil && u.Role == "admin" {
		center = object{}
		if disk := storage(tx); disk != nil && disk.Total > 0 && float64(disk.Available) <= float64(disk.Total)*0.1 {
			center["diskLow"] = true
		}
	}
	if failed(w, err) || failed(w, tx.Commit()) {
		return
	}
	if center != nil {
		if report := snapshot.Inspect(os.Getenv("LOGSCOPE_BACKUP_DIR"), time.Now()); report != nil {
			center["backup"] = report.State
		}
	}
	installURL := ""
	if u.Role == "admin" {
		installURL = s.publicURL
	}
	respond(w, object{"center": center, "user": u, "agents": agents, "buckets": bins, "start": start, "end": end, "alarms": top, "open": open, "healthOpen": healthOpen, "demo": s.demo, "installURL": installURL})
}

func filter(r *http.Request) (string, []any) {
	q := r.URL.Query()
	clause := agentScope(r.Context(), "a.id")
	var args []any
	for _, f := range [][2]string{{"agent", "a.id=?"}, {"source", "s.id=?"}, {"before", "x.id<?"}, {"from", "x.time>=?"}, {"to", "x.time<?"}} {
		if f[0] == "before" && r.URL.Path == "/api/v1/alarms" {
			continue
		}
		if v := number(q.Get(f[0])); v > 0 && (!strings.HasPrefix(f[1], "x.time") || r.URL.Path == "/api/v1/logs") {
			clause += " AND " + f[1]
			args = append(args, v)
		}
	}
	if v := strings.TrimSpace(q.Get("q")); v != "" {
		needle := logtext.Fold(v)
		if strings.Contains(needle, "i") || utf8.RuneCountInString(needle) != len(needle) {
			clause += " AND instr(log_fold(x.message),?)>0"
		} else {
			clause += " AND instr(lower(x.message),?)>0"
		}
		args = append(args, needle)
	}
	return clause, args
}

type logRow struct {
	Kube      json.RawMessage `json:"kube,omitempty"`
	ID        int64           `json:"id"`
	Time      int64           `json:"time"`
	Level     string          `json:"level"`
	Message   string          `json:"message"`
	SourceID  int64           `json:"sourceId"`
	Source    string          `json:"source"`
	Kind      string          `json:"kind"`
	AgentID   int64           `json:"agentId"`
	Agent     string          `json:"agent"`
	Exclusion string          `json:"exclusion"`
	Truncated bool            `json:"truncated,omitempty"`
}

func logFilter(r *http.Request) (string, []any) {
	where, args := filter(r)
	if r.URL.Query().Get("events") == "1" {
		where += " AND EXISTS(SELECT 1 FROM kube_records kr WHERE kr.log_id=x.id AND kr.event=1)"
	}
	if level := r.URL.Query().Get("level"); level != "" {
		where += " AND x.level=?"
		if level == "critical" || level == "error" || level == "warning" {
			where += " AND x.level IN ('critical','error','warning')"
		}
		args = append(args, level)
	}
	return where, args
}

func (s *Server) logs(w http.ResponseWriter, r *http.Request) {
	where, args := logFilter(r)
	if raw := r.URL.Query().Get("id"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 1 {
			fail(w, 400, "Geçersiz log kimliği.")
			return
		}
		where += " AND x.id=?"
		args = append(args, id)
	}
	results, err := s.readLogs(r.Context(), where+" ORDER BY x.id DESC", args, false)
	if !failed(w, err) {
		page(w, results)
	}
}

const pageSize = 100
const previewBytes = 4096

// Filter on the full message, but bound the cost of each live frame.
// The detail view can retrieve the complete record by its immutable ID.
type logQuery interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// A time range may cover millions of rows. Probe a bounded tail by row ID
// before sorting the older range. Use a single WAL snapshot across both
// queries. Event time need not be monotonic (late arrivals are common).
func (s *Server) readLogs(ctx context.Context, clause string, args []any, preview bool) ([]logRow, error) {
	const limit = pageSize + 1
	if preview || !strings.Contains(clause, "x.time") || strings.Contains(clause, "x.id=?") || !strings.HasSuffix(clause, " ORDER BY x.id DESC") {
		return queryLogs(ctx, s.readers, clause, args, preview, false, limit)
	}
	tx, err := s.readers.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var head int64
	if err = tx.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM logs").Scan(&head); err != nil {
		return nil, err
	}
	floor := max(int64(0), head-4096)
	recent, err := queryLogs(ctx, tx, " AND x.id>? "+clause, append([]any{floor}, args...), false, true, limit)
	if err != nil {
		return nil, err
	}
	if floor > 0 && len(recent) < limit {
		rest, err := queryLogs(ctx, tx, " AND x.id<=? "+clause, append([]any{floor}, args...), false, false, limit-len(recent))
		if err != nil {
			return nil, err
		}
		recent = append(recent, rest...)
	}
	return recent, tx.Commit()
}

func queryLogs(ctx context.Context, db logQuery, clause string, args []any, preview, tail bool, limit int) ([]logRow, error) {
	indexHint := ""
	if tail {
		indexHint = " NOT INDEXED"
	}
	message := "x.message"
	if preview {
		message = "coalesce(substr(cast(x.message AS blob),1," + strconv.Itoa(previewBytes+1) + "),'')"
	}
	rows, err := db.QueryContext(ctx, `SELECT x.id,x.time,x.level,`+message+`,s.id,s.name,s.kind,a.id,a.name,coalesce(e.reason,''),coalesce((SELECT origin FROM kube_records WHERE log_id=x.id),'')
 FROM logs x`+indexHint+` JOIN sources s ON x.source_id=s.id JOIN agents a ON s.agent_id=a.id
 LEFT JOIN log_exclusions e ON e.log_id=x.id WHERE 1=1 `+clause+" LIMIT "+strconv.Itoa(limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	results := []logRow{}
	for rows.Next() {
		var row logRow
		var kube string
		if err := rows.Scan(&row.ID, &row.Time, &row.Level, &row.Message, &row.SourceID, &row.Source, &row.Kind, &row.AgentID, &row.Agent, &row.Exclusion, &kube); err != nil {
			return nil, err
		}
		if kube != "" {
			row.Kube = json.RawMessage(kube)
		}
		if preview && len(row.Message) > previewBytes {
			end := previewBytes
			for end > 0 && !utf8.RuneStart(row.Message[end]) {
				end--
			}
			row.Message, row.Truncated = row.Message[:end], true
		}
		results = append(results, row)
	}
	return results, rows.Err()
}

func page[T any](w http.ResponseWriter, rows []T) {
	respond(w, object{"rows": rows[:min(len(rows), pageSize)], "more": len(rows) > pageSize})
}
func readAlarms(tx *sql.Tx, clause string, args ...any) ([]object, error) {
	rows, err := tx.Query(`SELECT x.id,x.first_seen,x.last_seen,x.severity,x.occurrences,x.message,x.resolved,
        coalesce(s.id,0),coalesce(s.name,''),coalesce(s.kind,'agent'),a.id,a.name,x.category,x.resolution,CASE WHEN x.resolved IS NULL THEN `+alarmPauseUntil+` ELSE 0 END
        FROM alarms x LEFT JOIN sources s ON x.source_id=s.id JOIN agents a ON coalesce(x.agent_id,s.agent_id)=a.id WHERE 1=1 `+clause, append([]any{now()}, args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	alarms := []object{}
	for rows.Next() {
		var id, first, last, count, src, aid, pauseUntil int64
		var severity, msg, sourceName, kind, agent, category, resolution string
		var resolved *int64
		if err := rows.Scan(&id, &first, &last, &severity, &count, &msg, &resolved, &src, &sourceName, &kind, &aid, &agent, &category, &resolution, &pauseUntil); err != nil {
			return nil, err
		}
		alarms = append(alarms, object{"id": id, "first": first, "last": last, "level": severity, "count": count, "message": msg,
			"resolved": resolved, "sourceId": src, "source": sourceName, "kind": kind, "agentId": aid, "agent": agent, "category": category, "resolution": resolution, "pauseUntil": pauseUntil})
	}
	return alarms, rows.Err()
}
func (s *Server) alarms(w http.ResponseWriter, r *http.Request) {
	where, args := filter(r)
	q := r.URL.Query()
	if level := q.Get("level"); level != "" {
		if level != "critical" && level != "error" && level != "custom" && level != "warning" {
			fail(w, 400, "Geçersiz alarm seviyesi.")
			return
		}
		where += " AND x.severity=?"
		args = append(args, level)
	}
	if q.Has("before") || q.Has("beforeLast") {
		id, last := number(q.Get("before")), number(q.Get("beforeLast"))
		if id < 1 || q.Has("beforeLast") && last < 1 {
			fail(w, 400, "Geçersiz alarm sayfası.")
			return
		}
		if last > 0 {
			where += " AND (x.last_seen,x.id)<(?,?)"
			args = append(args, last, id)
		} else {
			// Older clients sent only the last ID. Resolve its timestamp in scope.
			where += " AND (x.last_seen,x.id)<(SELECT b.last_seen,b.id FROM alarms b LEFT JOIN sources bs ON b.source_id=bs.id WHERE b.id=?" + agentScope(r.Context(), "coalesce(b.agent_id,bs.agent_id)") + ")"
			args = append(args, id)
		}
	}
	if id := number(r.URL.Query().Get("id")); id > 0 {
		where += " AND x.id=?"
		args = append(args, id)
	}
	switch c := r.URL.Query().Get("category"); c {
	case "", "all":
	case "health":
		where += " AND x.category!='log'"
	case "log", "agent_offline", "gpu_driver", "disk_full", "service_down", "container_down", "kubernetes":
		where += " AND x.category=?"
		args = append(args, c)
	default:
		fail(w, 400, "Geçersiz alarm türü.")
		return
	}
	switch r.URL.Query().Get("state") {
	case "all":
	case "closed":
		where += " AND x.resolved IS NOT NULL"
	default:
		where += " AND x.resolved IS NULL"
	}
	tx, err := s.readers.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	alarms, err := readAlarms(tx, where+" ORDER BY x.last_seen DESC,x.id DESC LIMIT 101", args...)
	if !failed(w, err) && !failed(w, tx.Commit()) {
		page(w, alarms)
	}
}
func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	id := number(r.PathValue("id"))
	var category, target string
	if failed(w, tx.QueryRow(`SELECT x.category,agent.name||coalesce(' / '||s.name,'') FROM alarms x LEFT JOIN sources s ON s.id=x.source_id
 JOIN agents agent ON agent.id=coalesce(x.agent_id,s.agent_id)
 WHERE x.id=? AND x.resolved IS NULL`+agentScope(r.Context(), "coalesce(x.agent_id,s.agent_id)"), id).Scan(&category, &target)) {
		return
	}
	if category != "log" {
		fail(w, 409, "Sağlık alarmı, bağlantı veya çalışma durumu doğrulandığında otomatik kapanır.")
		return
	}
	if failed(w, closeAlarm(tx, id, "resolved")) || failed(w, s.commitChange(tx, r, id, target, "")) {
		return
	}
	respond(w, object{"ok": true})
}

// A mixed or stale selection fails as one unit, including audit and delivery changes.
func (s *Server) resolveMany(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IDs []int64 `json:"ids"`
	}
	if !parse(w, r, &req) {
		return
	}
	if len(req.IDs) < 1 || len(req.IDs) > 100 {
		fail(w, 400, "1–100 açık log alarmı seçin.")
		return
	}
	seen := map[int64]bool{}
	for _, id := range req.IDs {
		if id < 1 || seen[id] {
			fail(w, 400, "Geçersiz veya yinelenen alarm seçimi.")
			return
		}
		seen[id] = true
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	for _, id := range req.IDs {
		var target string
		err = tx.QueryRow(`SELECT a.name||' / '||s.name FROM alarms x JOIN sources s ON s.id=x.source_id
   JOIN agents a ON a.id=s.agent_id WHERE x.id=? AND x.category='log' AND x.resolved IS NULL`+agentScope(r.Context(), "s.agent_id"), id).Scan(&target)
		if err == sql.ErrNoRows {
			fail(w, 409, "Seçilen açık log alarmlarından biri artık kullanılamıyor. Listeyi yenileyin.")
			return
		}
		if failed(w, err) || failed(w, closeAlarm(tx, id, "resolved")) {
			return
		}
		if !s.demo {
			_, err = changeEvent(r, id, target, "Toplu çözüm").insert(tx)
			if failed(w, err) {
				return
			}
		}
	}
	if !failed(w, tx.Commit()) {
		respond(w, object{"resolved": len(req.IDs)})
	}
}
