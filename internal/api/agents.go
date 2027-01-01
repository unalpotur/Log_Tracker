package api

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"logscope/internal/model"
)

func (s *Server) createAgent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if !parse(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 100 || strings.ContainsAny(name, "\r\n\x00") {
		fail(w, 400, "Geçerli bir ajan adı girin.")
		return
	}
	key := secret()
	var id int64
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	err = tx.QueryRow("INSERT INTO agents(id,name,token_hash) VALUES((SELECT max(agent_floor,coalesce((SELECT max(id) FROM agents),0))+1 FROM history_settings WHERE id=1),?,?) ON CONFLICT(name) DO NOTHING RETURNING id", name, digest(key)).Scan(&id)
	if err == sql.ErrNoRows {
		fail(w, 409, "Bu ad daha önce kullanılmış.")
		return
	}
	if !failed(w, err) && !failed(w, s.commitChange(tx, r, id, name, "")) {
		respond(w, object{"id": id, "token": key})
	}
}

func (s *Server) rotate(w http.ResponseWriter, r *http.Request) {
	id := number(r.PathValue("id"))
	key := secret()
	var name string
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	err = tx.QueryRow(`UPDATE agents SET token_hash=? WHERE id=?
 AND NOT EXISTS (SELECT 1 FROM agent_state WHERE agent_id=agents.id AND removed>0)
 AND NOT EXISTS (SELECT 1 FROM agent_jobs WHERE agent_id=agents.id AND finished=0) RETURNING name`, digest(key), id).Scan(&name)
	if !failed(w, err) && !failed(w, s.commitChange(tx, r, id, name, "")) {
		respond(w, object{"id": id, "token": key})
	}
}

func recordQueue(tx *sql.Tx, id, at int64, q *model.QueueReport) error {
	if q == nil {
		_, err := tx.Exec("DELETE FROM agent_queues WHERE agent_id=?", id)
		return err
	}
	q.ReportedAt = at
	q.PendingDocker = nil
	data, err := json.Marshal(q)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO agent_queues(agent_id,status) VALUES(?,?)
        ON CONFLICT(agent_id) DO UPDATE SET status=excluded.status`, id, string(data))
	return err
}

func (s *Server) syncAgent(w http.ResponseWriter, r *http.Request) {
	id := s.agentID(w, r)
	if id == 0 {
		return
	}
	var req model.Inventory
	if !parse(w, r, &req) {
		return
	}
	if req.Cluster != nil && !req.Cluster.Valid() || len(req.Sources) > 10000 || len(req.Host) > 255 || req.Host == "" || len(req.IP) > 64 || len(req.Issue) > 2048 {
		fail(w, 400, "Geçersiz makine bilgisi.")
		return
	}
	pending := map[int64]bool{}
	if q := req.Queue; q != nil {
		if q.Rejected < 0 || q.RejectedSource < 0 || q.Batches < 0 || q.Events < 0 || q.Bytes < 0 || q.Limit <= 0 || q.Oldest < 0 ||
			q.Limit > 4096<<20 || q.Bytes > 4096<<20 || q.Batches > q.Bytes || q.Events > q.Bytes ||
			(q.Batches == 0) != (q.Bytes == 0) || (q.Batches == 0) != (q.Oldest == 0) ||
			len(q.PendingDocker) > 10000 || int64(len(q.PendingDocker)) > q.Batches {
			fail(w, 400, "Geçersiz kuyruk bilgisi.")
			return
		}
		for _, source := range q.PendingDocker {
			if source <= 0 || pending[source] {
				fail(w, 400, "Geçersiz kuyruk kaynağı.")
				return
			}
			pending[source] = true
		}
	}
	seen := map[string]bool{}
	hasService := false
	for _, src := range req.Sources {
		hasService = hasService || src.Kind == "service"
		key := src.Kind + ":" + src.Key
		if (src.Kind != "service" && src.Kind != "file" && src.Kind != "docker" && src.Kind != model.Kubernetes) || src.Key == "" || len(src.Key) > 512 || src.Name == "" || len(src.Name) > 512 || len(src.Detail) > 1024 || len(src.State) > 50 || len(req.Errors[key]) > 2048 || seen[key] {
			fail(w, 400, "Geçersiz veya yinelenen kaynak bilgisi.")
			return
		}
		if (src.Kind == model.Kubernetes) != (src.Kube != nil) || src.Kube != nil && (!src.Kube.Valid() || !req.Cluster.Includes(*src.Kube) || src.Key != src.Kube.Key() || src.Name != src.Kube.Label()) {
			fail(w, 400, "Geçersiz Kubernetes kaynak kimliği.")
			return
		}
		if c := src.Compose; c != nil && (src.Kind != "docker" || !c.Valid()) {
			fail(w, 400, "Geçersiz Compose bilgisi.")
			return
		}
		seen[key] = true
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if hasService && failed(w, promoteKey(tx, r, id)) {
		return
	}
	if !validAgentTx(w, r, tx, id) {
		return
	}
	at := now()
	if failed(w, recordQueue(tx, id, at, req.Queue)) || failed(w, recordAccess(tx, id, r.Header.Get("X-Logscope-Access"))) {
		return
	}
	if failed(w, recordBuild(tx, id, r.Header.Get("X-Logscope-Build"), at)) {
		return
	}
	issue := req.Issue
	if stamp, e := strconv.ParseInt(r.Header.Get("X-Logscope-Time"), 10, 64); e == nil && stamp > 0 && (stamp > at+minute || stamp < at-minute) {
		issue = strings.TrimPrefix(issue+fmt.Sprintf(" · Ajan saat farkı %+d saniye. Zaman eşitlemesini kontrol edin.", (stamp-at)/1000), " · ")
	}
	if req.Cluster != nil && req.Cluster.Issue != "" {
		if issue != "" {
			issue += " · "
		}
		issue += req.Cluster.Issue
	}
	_, err = tx.Exec("UPDATE agents SET host=?,ip=?,issue=? WHERE id=?", req.Host, req.IP, issue, id)
	if failed(w, err) {
		return
	}
	if req.Cluster != nil {
		data, err := json.Marshal(req.Cluster)
		if failed(w, err) {
			return
		}
		_, err = tx.Exec(`INSERT INTO kube_clusters(agent_id,inventory) VALUES(?,?) ON CONFLICT(agent_id) DO UPDATE SET inventory=excluded.inventory`, id, string(data))
		if failed(w, err) {
			return
		}
	} else if _, err = tx.Exec("DELETE FROM kube_clusters WHERE agent_id=?", id); failed(w, err) {
		return
	}
	// A missing source remains addressable for historical queries and retains its selection.
	_, err = tx.Exec("UPDATE sources SET present=0 WHERE agent_id=?", id)
	if failed(w, err) {
		return
	}
	// Merged inventory placeholders must never get reissued to unrelated sources.
	stmt, err := tx.Prepare(`INSERT INTO sources(id,agent_id,kind,key,name,detail,state,issue)
        VALUES(max((SELECT source_floor FROM history_settings WHERE id=1),coalesce((SELECT max(id) FROM sources),0),coalesce((SELECT max(retired_id) FROM docker_replacements),0))+1,?,?,?,?,?,?,?)
        ON CONFLICT(agent_id,kind,key) DO UPDATE SET present=1,name=excluded.name, detail=excluded.detail,
        state=excluded.state, issue=CASE WHEN tracked=1 THEN excluded.issue ELSE '' END RETURNING id`)
	if failed(w, err) {
		return
	}
	defer stmt.Close()
	for _, src := range req.Sources {
		issue := req.Errors[src.Kind+":"+src.Key]
		var sourceID int64
		err = stmt.QueryRow(id, src.Kind, src.Key, src.Name, src.Detail, src.State, issue).Scan(&sourceID)
		if failed(w, err) {
			return
		}
		if src.Kube != nil && failed(w, saveKubeResource(tx, sourceID, src.Kube, at)) {
			return
		}
		if src.Compose != nil && failed(w, rememberCompose(tx, sourceID, *src.Compose)) {
			return
		}
	}
	deferred := map[int64]bool{}
	if req.Issue == "" && failed(w, reconcileDocker(tx, id, at, pending, deferred)) {
		return
	}
	if failed(w, recordContact(tx, id, at)) || failed(w, checkSources(tx, id, at, req.Issue, deferred)) || failed(w, checkKubernetes(tx, id, at, req.Cluster)) {
		return
	}
	rows, err := tx.Query("SELECT id,kind,key,cursor,since,coalesce((SELECT position FROM file_positions WHERE source_id=sources.id AND since=sources.since),''),coalesce((SELECT json_extract(config,'$.multiline') FROM source_rules WHERE source_id=sources.id),0) FROM sources WHERE agent_id=? AND tracked=1 AND (present=1 OR ?) ORDER BY id", id, req.Queue != nil)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	watches := []model.Watch{}
	for rows.Next() {
		var item model.Watch
		if failed(w, rows.Scan(&item.ID, &item.Kind, &item.Key, &item.From, &item.Since, &item.FilePosition, &item.Multiline)) {
			return
		}
		if req.Queue == nil && item.Kind != "file" {
			item.Since = 0
		}
		watches = append(watches, item)
	}
	if failed(w, rows.Err()) || failed(w, tx.Commit()) {
		return
	}
	respond(w, watches)
}

func (s *Server) changeWatch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		KubePolicy         *kubePolicy `json:"kubePolicy"`
		Tracked            *bool       `json:"tracked"`
		FollowReplacements *bool       `json:"followReplacements"`
		Rule               *string     `json:"rule"`
		Rules              *ruleSet    `json:"rules"`
		Policy             *policy     `json:"policy"`
		HealthEnabled      *bool       `json:"healthEnabled"`
	}
	if !parse(w, r, &req) {
		return
	}
	hasSettings := req.KubePolicy != nil || req.Rule != nil || req.Rules != nil || req.Policy != nil || req.HealthEnabled != nil
	if (req.Tracked != nil && hasSettings) || (req.Tracked == nil && !hasSettings && req.FollowReplacements == nil) {
		fail(w, 400, "Takip durumu ve alarm ayarlarını ayrı gönderin.")
		return
	}
	if req.Policy != nil && !req.Policy.valid() {
		fail(w, 400, "Eşik 1–1000, pencere 1–1440, diğer süreler 0–1440 olmalı.")
		return
	}
	if req.Rules != nil {
		if problem := req.Rules.prepare(""); problem != nil {
			problem.send(w)
			return
		}
	}
	id := number(r.PathValue("id"))
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	var archived bool
	var target, kind string
	if failed(w, tx.QueryRow(`SELECT coalesce(a.removed,0)>0,agent.name||' / '||s.name,s.kind
 FROM sources s JOIN agents agent ON agent.id=s.agent_id LEFT JOIN agent_state a ON s.agent_id=a.agent_id WHERE s.id=?`+agentScope(r.Context(), "s.agent_id"), id).Scan(&archived, &target, &kind)) {
		return
	}
	if archived {
		fail(w, 409, "Kaldırılmış ajanın takip ayarları değiştirilemez.")
		return
	}
	if kp := req.KubePolicy; kp != nil {
		if kind != model.Kubernetes || kp.Delay < 0 || kp.Delay > 86400 || kp.Restarts < 1 || kp.Restarts > 1000 {
			fail(w, 400, "Kubernetes bekleme süresi 0–86400 saniye, yeniden başlatma eşiği 1–1000 olmalı.")
			return
		}
		if _, err = tx.Exec("UPDATE kube_sources SET delay_seconds=?,restart_limit=? WHERE source_id=?", kp.Delay, kp.Restarts, id); failed(w, err) {
			return
		}
	}
	if req.FollowReplacements != nil {
		if kind != "docker" {
			fail(w, 400, "Otomatik eşleştirme yalnızca Docker kaynaklarında kullanılabilir.")
			return
		}
		_, err = tx.Exec(`INSERT INTO docker_tracking(source_id,automatic) VALUES(?,?)
 ON CONFLICT(source_id) DO UPDATE SET automatic=excluded.automatic`, id, *req.FollowReplacements)
		if failed(w, err) {
			return
		}
		if !*req.FollowReplacements {
			if _, err = tx.Exec("UPDATE sources SET issue='' WHERE id=? AND present=0", id); failed(w, err) {
				return
			}
		}
	}
	if hasSettings {
		var rule string
		if failed(w, tx.QueryRow("SELECT rule FROM sources WHERE id=?", id).Scan(&rule)) {
			return
		}
		if req.Rule != nil {
			rule = strings.TrimSpace(*req.Rule)
		}
		if problem := validateSimple(rule); problem != nil {
			problem.send(w)
			return
		}
		if failed(w, tx.QueryRow("UPDATE sources SET rule=? WHERE id=? RETURNING id", rule, id).Scan(&id)) {
			return
		}
		if req.Policy != nil {
			err = savePolicy(tx, id, *req.Policy)
		}
		if err == nil && req.Rules != nil {
			err = saveRules(tx, id, *req.Rules)
		}
		if err == nil && req.HealthEnabled != nil {
			_, err = tx.Exec(`INSERT INTO source_health(source_id,enabled) VALUES(?,?)
 ON CONFLICT(source_id) DO UPDATE SET enabled=excluded.enabled`, id, *req.HealthEnabled)
		}
	} else if req.Tracked != nil {
		t := time.Now().UnixMilli()
		err = tx.QueryRow(`UPDATE sources SET tracked=?,
        since=CASE WHEN tracked=0 AND ? THEN max(since+1,?) ELSE since END,
        cursor=CASE WHEN tracked=0 AND ? THEN max(since+1,?) ELSE cursor END,
        issue=CASE WHEN ? THEN issue ELSE '' END
        WHERE id=? AND (present=1 OR NOT ?) RETURNING id`, *req.Tracked, *req.Tracked, t, *req.Tracked, t, *req.Tracked, id, *req.Tracked).Scan(&id)
	}
	if err == nil && ((req.Tracked != nil && !*req.Tracked) || (req.HealthEnabled != nil && !*req.HealthEnabled)) {
		err = stopSourceHealth(tx, id)
	}
	if failed(w, err) {
		return
	}
	var changes []string
	if kp := req.KubePolicy; kp != nil {
		changes = append(changes, fmt.Sprintf("Kubernetes bekleme %d sn · Yeniden başlatma %d", kp.Delay, kp.Restarts))
	}
	if req.Tracked != nil {
		changes = append(changes, "Takip "+onOff(*req.Tracked))
	}
	if req.FollowReplacements != nil {
		changes = append(changes, "Otomatik eşleştirme "+onOff(*req.FollowReplacements))
	}
	if req.Rule != nil || req.Rules != nil {
		changes = append(changes, "Kural ayarları kaydedildi")
	}
	if p := req.Policy; p != nil {
		changes = append(changes, fmt.Sprintf("Eşik %d olay / %d dk · Tekrar %d dk · Sessiz süre %d dk · Susturma %s", p.Threshold, p.Window, p.Repeat, p.Quiet, onOff(p.Muted)))
	}
	if req.HealthEnabled != nil {
		changes = append(changes, "Sağlık alarmı "+onOff(*req.HealthEnabled))
	}
	if !failed(w, s.commitChange(tx, r, id, target, strings.Join(changes, " · "))) {
		respond(w, object{"ok": true})
	}
}

func (s *Server) sources(w http.ResponseWriter, r *http.Request) {
	id := number(r.PathValue("id"))
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if !visibleAgent(w, r, tx, id) {
		return
	}
	rows, err := tx.Query(`SELECT s.id,kind,key,name,detail,state,present,tracked,since,cursor,issue,rule,
 COALESCE(p.threshold,1),COALESCE(p.window_min,5),COALESCE(p.repeat_min,0),COALESCE(p.quiet_min,0),COALESCE(p.muted,0),
        (SELECT count(*) FROM alarms WHERE source_id=s.id AND resolved IS NULL), COALESCE(h.enabled,1),COALESCE(r.config,'null'),
        COALESCE(d.automatic,1),COALESCE(d.project,''),COALESCE(d.service,''),COALESCE(d.one_off,0),coalesce(k.resource,'null'),coalesce(k.observed,0),coalesce(k.delay_seconds,0),coalesce(k.restart_limit,0),
        coalesce((SELECT ends FROM maintenance_windows w WHERE w.agent_id=s.agent_id AND w.stopped=0
        AND (w.source_id IS NULL OR w.source_id=s.id) AND ? BETWEEN w.starts AND w.ends-1),0),
        CASE WHEN k.source_id IS NOT NULL THEN coalesce((
          SELECT l.time FROM logs l WHERE l.source_id=s.id
          AND EXISTS(SELECT 1 FROM kube_records kr WHERE kr.log_id=l.id AND kr.event=0)
          ORDER BY l.time DESC,l.id DESC LIMIT 1
        ),0) ELSE 0 END
        FROM sources s LEFT JOIN source_policies p ON p.source_id=s.id LEFT JOIN source_health h ON h.source_id=s.id
        LEFT JOIN source_rules r ON r.source_id=s.id
        LEFT JOIN docker_tracking d ON d.source_id=s.id LEFT JOIN kube_sources k ON k.source_id=s.id
        WHERE s.agent_id=? ORDER BY tracked DESC,present DESC, name COLLATE NOCASE`, now(), id)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	result := []object{}
	for rows.Next() {
		var id, since, cursor, alarms, pauseUntil int64
		var kind, key, name, detail, state, issue, rule, rules string
		var present, tracked, healthEnabled bool
		var p policy
		var automatic bool
		var compose model.Compose
		var kube string
		var kp kubePolicy
		var observed, lastLogAt int64
		if failed(w, rows.Scan(&id, &kind, &key, &name, &detail, &state, &present, &tracked, &since, &cursor, &issue, &rule, &p.Threshold, &p.Window, &p.Repeat, &p.Quiet, &p.Muted, &alarms, &healthEnabled, &rules, &automatic, &compose.Project, &compose.Service, &compose.OneOff, &kube, &observed, &kp.Delay, &kp.Restarts, &pauseUntil, &lastLogAt)) {
			return
		}
		item := object{"id": id, "pauseUntil": pauseUntil, "kind": kind, "key": key, "name": name, "detail": detail, "state": state, "present": present, "tracked": tracked, "since": since, "cursor": cursor, "issue": issue, "rule": rule, "rules": json.RawMessage(rules), "policy": p, "alarms": alarms, "healthEnabled": healthEnabled}
		if kind == model.Kubernetes {
			item["kube"] = json.RawMessage(kube)
			item["kubePolicy"] = kp
			item["observed"] = observed
			item["lastLogAt"] = lastLogAt
		}
		if kind == "docker" {
			item["followReplacements"] = automatic && !compose.OneOff
			if compose != (model.Compose{}) {
				item["compose"] = compose
			}
		}
		result = append(result, item)
	}
	if !failed(w, rows.Err()) && !failed(w, tx.Commit()) {
		respond(w, result)
	}
}
