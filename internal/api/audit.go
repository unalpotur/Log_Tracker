package api

import (
	"database/sql"
	"errors"
	"log"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// Only registered operations are audited. Never store raw URLs, request/response
// bodies, login input, session IDs, installation tickets or error messages.
var auditActions = map[string]string{
	"POST /api/v1/maintenance-windows":         "notification.window_create",
	"DELETE /api/v1/maintenance-windows/{id}":  "notification.window_stop",
	"PUT /api/v1/session/mfa":                  "session.mfa",
	"POST /api/v1/session/mfa/setup":           "session.mfa",
	"PUT /api/v1/session/password":             "session.password",
	"POST /api/v1/access/users":                "access.user_create",
	"PUT /api/v1/access/users/{id}":            "access.user_update",
	"DELETE /api/v1/access/users/{id}":         "access.user_delete",
	"POST /api/v1/access/groups":               "access.group_create",
	"PUT /api/v1/access/groups/{id}":           "access.group_update",
	"DELETE /api/v1/access/groups/{id}":        "access.group_delete",
	"POST /api/v1/agents":                      "agent.create",
	"PUT /api/v1/agents/{id}/disk":             "agent.disk",
	"POST /api/v1/agents/{id}/rotate":          "agent.rotate",
	"POST /api/v1/agents/{id}/maintenance":     "agent.maintenance",
	"POST /api/v1/installs":                    "agent.install",
	"PATCH /api/v1/sources/{id}":               "monitoring.source",
	"POST /api/v1/alarms/resolve":              "monitoring.resolve",
	"POST /api/v1/alarms/{id}/resolve":         "monitoring.resolve",
	"POST /api/v1/notifications/targets":       "notification.save",
	"PUT /api/v1/notifications/{kind}":         "notification.save",
	"PUT /api/v1/notifications/{kind}/routing": "notification.routing",
	"DELETE /api/v1/notifications/{kind}":      "notification.delete",
	"POST /api/v1/notifications/{kind}/test":   "notification.test",
	"PUT /api/v1/protection/masking":           "protection.masking",
	"PUT /api/v1/protection/retention":         "protection.retention",
	"PUT /api/v1/protection/history":           "protection.history",
	"POST /api/v1/protection/purge":            "protection.purge",
	"POST /api/v1/protection/cleanup":          "protection.cleanup",
	"PUT /api/v1/analysis/settings":            "analysis.settings",
}

type auditEvent struct {
	ID       int64  `json:"id"`
	At       int64  `json:"at"`
	Finished int64  `json:"finished,omitempty"`
	ActorID  *int64 `json:"actorId"`
	Username string `json:"username"`
	Role     string `json:"role"`
	IP       string `json:"ip"`
	Action   string `json:"action"`
	TargetID int64  `json:"targetId,omitempty"`
	Target   string `json:"target"`
	Detail   string `json:"detail"`
	Outcome  string `json:"outcome"`
	Status   int    `json:"status,omitempty"`
}

func auditFor(r *http.Request, u identity, action string) auditEvent {
	e := auditEvent{Action: action, Username: u.Username, Role: u.Role, Outcome: "success"}
	if u.Username != "" {
		e.ActorID = &u.ID
	}
	// Forwarded headers are not a trusted source of client addresses.
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	if ip := net.ParseIP(host); ip != nil {
		e.IP = ip.String()
	}
	return e
}

func changeEvent(r *http.Request, id int64, target, detail string) auditEvent {
	e := auditFor(r, actor(r.Context()), auditActions[r.Pattern])
	e.TargetID, e.Target, e.Detail = id, target, detail
	return e
}

type auditWriter interface {
	Exec(string, ...any) (sql.Result, error)
}

func (e auditEvent) insert(db auditWriter) (int64, error) {
	if e.Action == "" {
		return 0, errors.New("denetim işlemi tanımsız")
	}
	res, err := db.Exec(`INSERT INTO audit_events(at,actor_id,username,role,ip,action,target_id,target,target_search,detail,outcome,status)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, now(), e.ActorID, e.Username, e.Role, e.IP, e.Action, e.TargetID, e.Target, strings.ToLower(e.Target), e.Detail, e.Outcome, e.Status)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SQLite changes and their audit entries must either both commit or both roll back.
func (s *Server) commitChange(tx *sql.Tx, r *http.Request, id int64, target, detail string) error {
	if !s.demo {
		if _, err := changeEvent(r, id, target, detail).insert(tx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// For rejected requests and non-SQLite operations there is no transaction
// to roll back. Failures here must never prevent sign-out or grant access.
func (s *Server) recordAudit(e auditEvent) {
	if !s.demo {
		if _, err := e.insert(s.db); err != nil {
			log.Print("Denetim kaydı yazılamadı.")
		}
	}
}

type auditResponse struct {
	http.ResponseWriter
	status int
}

func (w *auditResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *auditResponse) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// Called after the handler returns, so the single database connection has
// already been released even on early returns from a transaction.
func (s *Server) auditFailure(w *auditResponse, r *http.Request, u identity, action string) {
	if w.status < 400 {
		return
	}
	e := auditFor(r, u, action)
	if action == "" {
		// A registered pattern can have placeholders but never actual job IDs.
		e.Action, e.Target = "access.denied", r.Pattern
	} else if id, err := strconv.ParseInt(r.PathValue("id"), 10, 64); err == nil && id > 0 {
		e.TargetID = id
	}
	e.Status, e.Outcome = w.status, "rejected"
	if w.status >= 500 {
		e.Outcome = "failed"
	}
	s.recordAudit(e)
}

func finishAudit(db auditWriter, job installation, stage string) error {
	if job.auditID == 0 {
		return nil
	}
	outcome := "failed"
	switch stage {
	case "ready":
		outcome = "success"
	case "pending":
		outcome = "pending"
	}
	_, err := db.Exec(`UPDATE audit_events SET finished=?,outcome=?,target_id=? WHERE id=? AND outcome='running'`, now(), outcome, job.AgentID, job.auditID)
	return err
}

func onOff(enabled bool) string {
	if enabled {
		return "açık"
	}
	return "kapalı"
}

func (s *Server) auditList(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query()
	category, outcome, search := p.Get("category"), p.Get("outcome"), strings.TrimSpace(p.Get("q"))
	if !slices.Contains([]string{"", "session", "access", "agent", "monitoring", "notification", "protection", "analysis"}, category) ||
		!slices.Contains([]string{"", "success", "rejected", "failed", "running", "pending", "interrupted"}, outcome) || len(search) > 512 {
		fail(w, 400, "Geçersiz denetim filtresi.")
		return
	}
	where := " WHERE 1=1"
	var args []any
	var from int64
	for _, filter := range []struct{ key, clause string }{{"from", "at>=?"}, {"to", "at<?"}, {"before", "id<?"}} {
		if !p.Has(filter.key) {
			continue
		}
		value, err := strconv.ParseInt(p.Get(filter.key), 10, 64)
		if err != nil || value < 0 || (filter.key == "before" && value == 0) || (filter.key == "to" && value < from) {
			fail(w, 400, "Geçersiz zaman aralığı veya sayfa sınırı.")
			return
		}
		if filter.key == "from" {
			from = value
		}
		where += " AND " + filter.clause
		args = append(args, value)
	}
	if category != "" {
		where += " AND action GLOB ?"
		args = append(args, category+".*")
	}
	if outcome != "" {
		where += " AND outcome=?"
		args = append(args, outcome)
	}
	if search != "" {
		// SQLite lower() handles only ASCII. Fold Turkish group names in Go.
		search = strings.ToLower(search)
		where += ` AND (instr(username,?) OR instr(target_search,?) OR instr(ip,?))`
		args = append(args, search, search, search)
	}
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,at,finished,actor_id,username,role,ip,action,target_id,target,detail,outcome,status
 FROM audit_events`+where+" ORDER BY id DESC LIMIT ?", append(args, pageSize+1)...)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	events := []auditEvent{}
	for rows.Next() {
		var e auditEvent
		if failed(w, rows.Scan(&e.ID, &e.At, &e.Finished, &e.ActorID, &e.Username, &e.Role, &e.IP, &e.Action, &e.TargetID, &e.Target, &e.Detail, &e.Outcome, &e.Status)) {
			return
		}
		events = append(events, e)
	}
	if !failed(w, rows.Err()) {
		page(w, events)
	}
}
