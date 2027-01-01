package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
)

// All consumers use the same predicate. x is the alarm, s its optional
// source and p the channel policy. EXISTS keeps overlapping rules idempotent.
// Health alarms have their own type, independent of the underlying severity.
const routeMatches = `(p.mode='all' OR EXISTS (
 SELECT 1 FROM notification_routes r WHERE r.kind=p.kind
 AND (r.scope='all'
   OR (r.scope='group' AND r.group_id=(SELECT group_id FROM customer_agents WHERE agent_id=coalesce(x.agent_id,s.agent_id)))
   OR (r.scope='agent' AND r.agent_id=coalesce(x.agent_id,s.agent_id))
   OR (r.scope='source' AND r.source_id=x.source_id AND r.agent_id=s.agent_id))
 AND (CASE WHEN x.category='log' THEN x.severity ELSE x.category END)
       IN (SELECT value FROM json_each(r.types))
))`

// Revoke pending messages, including retries and maintenance holds, in the
// transaction changing customer membership or channel rules. A later expansion
// must never resurrect an old message. Explicit test sends have no alarm.
func cancelUnrouted(tx *sql.Tx) (int64, error) {
	res, err := tx.Exec(`UPDATE deliveries AS d SET state='cancelled',finished=?,
 error='Bildirim yönlendirme kapsamından çıktı.'
 WHERE d.state='pending' AND d.alarm_id IS NOT NULL AND NOT EXISTS (
 SELECT 1 FROM alarms x LEFT JOIN sources s ON s.id=x.source_id
 JOIN notification_routing p ON p.kind=d.channel WHERE x.id=d.alarm_id AND `+routeMatches+`)`, now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

type routingRule struct {
	Scope    string   `json:"scope"`
	GroupID  int64    `json:"groupId,omitempty"`
	AgentID  int64    `json:"agentId,omitempty"`
	SourceID int64    `json:"sourceId,omitempty"`
	Types    []string `json:"types"`
}

type routingPolicy struct {
	Version int64         `json:"version"`
	Mode    string        `json:"mode"`
	Rules   []routingRule `json:"rules"`
}

func loadRouting(tx *sql.Tx, kind string) (routingPolicy, error) {
	p := routingPolicy{Rules: []routingRule{}}
	if err := tx.QueryRow("SELECT version,mode FROM notification_routing WHERE kind=?", kind).Scan(&p.Version, &p.Mode); err != nil || p.Mode == "all" {
		return p, err
	}
	rows, err := tx.Query(`SELECT scope,coalesce(group_id,0),coalesce(agent_id,0),coalesce(source_id,0),types
 FROM notification_routes WHERE kind=? ORDER BY position`, kind)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var r routingRule
		var raw []byte
		if err = rows.Scan(&r.Scope, &r.GroupID, &r.AgentID, &r.SourceID, &raw); err != nil {
			return p, err
		}
		if err = json.Unmarshal(raw, &r.Types); err != nil {
			return p, err
		}
		p.Rules = append(p.Rules, r)
	}
	return p, rows.Err()
}

// An empty kind means all sources, an agent or a customer group. The
// preview, unlike a rule, always describes a single source or machine.
func validRouteType(t, kind string) bool {
	switch t {
	case "critical", "error", "custom":
		return kind != "agent"
	case "agent_offline", "gpu_driver", "disk_full":
		return kind == "" || kind == "agent"
	case "service_down":
		return kind == "" || kind == "service" || kind == "file"
	case "kubernetes":
		return kind == "" || kind == "kubernetes"
	case "container_down":
		return kind == "" || kind == "docker"
	}
	return false
}

func routingTarget(tx *sql.Tx, agent, source int64) (string, error) {
	var kind string
	err := tx.QueryRow(`SELECT coalesce(s.kind,'agent') FROM agents a
 LEFT JOIN sources s ON s.agent_id=a.id AND s.id=?1 AND s.tracked=1
 WHERE a.id=?2 AND (?1=0 OR s.id IS NOT NULL)
 AND NOT EXISTS (SELECT 1 FROM agent_state WHERE agent_id=a.id AND removed>0)`, source, agent).Scan(&kind)
	return kind, err
}

func (r routingRule) validate(tx *sql.Tx) (string, error) {
	if r.GroupID < 0 || r.AgentID < 0 || r.SourceID < 0 || len(r.Types) == 0 || len(r.Types) > 8 {
		return "Kapsamı ve en az bir alarm türünü seçin.", nil
	}
	var kind string
	var err error
	switch {
	case r.Scope == "all" && r.GroupID == 0 && r.AgentID == 0 && r.SourceID == 0:
	case r.Scope == "group" && r.GroupID > 0 && r.AgentID == 0 && r.SourceID == 0:
		var id int64
		err = tx.QueryRow("SELECT id FROM customer_groups WHERE id=?", r.GroupID).Scan(&id)
	case r.Scope == "agent" && r.GroupID == 0 && r.AgentID > 0 && r.SourceID == 0:
		_, err = routingTarget(tx, r.AgentID, 0)
	case r.Scope == "source" && r.GroupID == 0 && r.AgentID > 0 && r.SourceID > 0:
		kind, err = routingTarget(tx, r.AgentID, r.SourceID)
	default:
		return "Kapsam ile seçilen hedef uyuşmuyor.", nil
	}
	if err != nil {
		return "", err
	}
	for i, t := range r.Types {
		if !validRouteType(t, kind) || slices.Contains(r.Types[:i], t) {
			return "Alarm türleri hedefe uygun ve birbirinden farklı olmalı.", nil
		}
	}
	return "", nil
}

func (s *Server) saveRouting(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	var p routingPolicy
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if !parse(w, r, &p) {
		return
	}
	if p.Version < 1 || (p.Mode != "all" && p.Mode != "filtered") || (p.Mode == "all") != (len(p.Rules) == 0) || len(p.Rules) > 32 {
		fail(w, 400, "Tüm alarmları veya 1–32 kural içeren filtreli gönderimi seçin.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	dest, err := findDestination(tx, kind)
	if failed(w, err) {
		return
	}
	err = tx.QueryRow("UPDATE notification_routing SET version=version+1,mode=? WHERE kind=? AND version=? RETURNING version", p.Mode, kind, p.Version).Scan(&p.Version)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Kanal veya yönlendirme değişti. Pencereyi kapatıp güncel ayarları açın.")
		return
	}
	if failed(w, err) {
		return
	}
	if _, err = tx.Exec("DELETE FROM notification_routes WHERE kind=?", kind); failed(w, err) {
		return
	}
	for i, rule := range p.Rules {
		problem, err := rule.validate(tx)
		if problem != "" {
			fail(w, 400, fmt.Sprintf("%d. kural — %s", i+1, problem))
			return
		}
		if errors.Is(err, sql.ErrNoRows) {
			fail(w, 404, fmt.Sprintf("%d. kuralın hedefi bulunamadı veya takip edilmiyor.", i+1))
			return
		}
		if failed(w, err) {
			return
		}
		for _, prev := range p.Rules[:i] {
			if rule.Scope == prev.Scope && rule.AgentID == prev.AgentID && rule.GroupID == prev.GroupID && rule.SourceID == prev.SourceID {
				fail(w, 400, "Aynı hedefin alarm türlerini tek kuralda seçin.")
				return
			}
		}
		raw, _ := json.Marshal(rule.Types)
		_, err = tx.Exec(`INSERT INTO notification_routes(kind,position,scope,group_id,agent_id,source_id,types)
 VALUES(?,?,?,nullif(?,0),nullif(?,0),nullif(?,0),?)`, kind, i, rule.Scope, rule.GroupID, rule.AgentID, rule.SourceID, string(raw))
		if failed(w, err) {
			return
		}
	}
	cancelled, err := cancelUnrouted(tx)
	if failed(w, err) {
		return
	}
	detail := "Tüm alarmlar"
	if p.Mode == "filtered" {
		detail = fmt.Sprintf("%d yönlendirme kuralı", len(p.Rules))
	}
	if cancelled != 0 {
		detail += fmt.Sprintf(" · %d gönderim iptal edildi", cancelled)
	}
	if !failed(w, s.commitChange(tx, r, 0, dest.title(), detail)) {
		respond(w, object{"version": p.Version, "cancelled": cancelled})
	}
}

// Load only names and identifiers for the editor, without account data,
// channel secrets, log contents or a full service inventory.
func (s *Server) routingTargets(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT id,name,0 AS agent_id,'group' AS kind FROM customer_groups
 UNION ALL SELECT id,name,agent_id,kind FROM sources s WHERE tracked=1 AND NOT EXISTS
 (SELECT 1 FROM agent_state WHERE agent_id=s.agent_id AND removed>0)
 ORDER BY name COLLATE NOCASE, id`)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	groups, sources := []object{}, []object{}
	for rows.Next() {
		var id, agent int64
		var name, kind string
		if failed(w, rows.Scan(&id, &name, &agent, &kind)) {
			return
		}
		if kind == "group" {
			groups = append(groups, object{"id": id, "name": name})
		} else {
			sources = append(sources, object{"id": id, "name": name, "agentId": agent, "kind": kind})
		}
	}
	if !failed(w, rows.Err()) {
		respond(w, object{"groups": groups, "sources": sources})
	}
}

func (s *Server) previewRouting(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AgentID  int64  `json:"agentId"`
		SourceID int64  `json:"sourceId"`
		Type     string `json:"type"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if !parse(w, r, &req) {
		return
	}
	if req.AgentID <= 0 || req.SourceID < 0 {
		fail(w, 400, "Ajanı ve hedefi seçin.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	kind, err := routingTarget(tx, req.AgentID, req.SourceID)
	if failed(w, err) {
		return
	}
	if !validRouteType(req.Type, kind) {
		fail(w, 400, "Bu hedef için uygun bir alarm türü seçin.")
		return
	}
	category := req.Type
	if category == "critical" || category == "error" || category == "custom" {
		category = "log"
	}
	rows, err := tx.Query(`WITH x(agent_id,source_id,category,severity) AS
 (VALUES(?,nullif(?,0),?,?))
 SELECT p.kind,dest.kind,dest.label,c.kind IS NOT NULL,coalesce(c.enabled,0),`+routeMatches+`,
 coalesce(sp.muted,0),`+alarmPauseUntil+`
 FROM notification_routing p JOIN notification_targets dest ON dest.id=p.kind AND dest.removed=0 CROSS JOIN x
 LEFT JOIN notification_channels c ON c.kind=p.kind
 LEFT JOIN sources s ON s.id=x.source_id LEFT JOIN source_policies sp ON sp.source_id=s.id
 ORDER BY p.kind`, req.AgentID, req.SourceID, category, req.Type, now())
	if failed(w, err) {
		return
	}
	defer rows.Close()
	results := []object{}
	var muted bool
	var pauseUntil int64
	for rows.Next() {
		var id, channel, label string
		var configured, enabled, matched bool
		if failed(w, rows.Scan(&id, &channel, &label, &configured, &enabled, &matched, &muted, &pauseUntil)) {
			return
		}
		results = append(results, object{"id": id, "name": label, "kind": channel, "configured": configured, "enabled": enabled, "matched": matched})
	}
	if !failed(w, rows.Err()) && !failed(w, tx.Commit()) {
		respond(w, object{"channels": results, "muted": muted, "pauseUntil": pauseUntil, "locked": s.notificationsLocked})
	}
}
