package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"logscope/internal/model"
)

var (
	critical  = regexp.MustCompile(`(?i)\b(fatal|critical|crit|panic|emerg|alert|out[ _-]?of[ _-]?memory(error)?|oom[_-]?killed)\b`)
	errorText = regexp.MustCompile(`(?i)\b(error|err|failed|failure|exception|[\w.]+exception|hata|segfault)\b`)
	warning   = regexp.MustCompile(`(?i)\b(warn|warning)\b|\buyarı(?:$|[[:space:]:])`)
)

func classify(level, message string) string {
	if level == "" && strings.HasPrefix(strings.TrimSpace(message), "{") {
		var data struct {
			Level    string `json:"level"`
			Severity string `json:"severity"`
		}
		if json.Unmarshal([]byte(message), &data) == nil {
			level = data.Level
			if level == "" {
				level = data.Severity
			}
		}
	}
	switch strings.ToLower(level) {
	case "critical", "crit", "fatal", "emerg", "emergency", "panic", "alert":
		return "critical"
	case "error", "err":
		return "error"
	case "warning", "warn":
		return "warning"
	case "info", "information", "notice", "debug", "trace":
		return "info"
	}
	switch {
	case critical.MatchString(message):
		return "critical"
	case errorText.MatchString(message):
		return "error"
	case warning.MatchString(message):
		return "warning"
	}
	return "info"
}

// store records every level. A repeated transmission must not increment alarms.
func store(tx *sql.Tx, sourceID int64, rules ruleSet, p policy, mask masker, e model.Event) error {
	level := classify(e.Level, e.Message)
	// Keep classification and rule checks faithful to the incoming event. Only
	// the redacted text may enter the archive, the stream and the alarm record.
	message := mask.apply(e.Message)
	inserted, err := tx.Exec(`INSERT INTO logs(id,source_id,uid,time,level,message)
 VALUES((SELECT max(log_floor,coalesce((SELECT max(id) FROM logs),0))+1 FROM archive_settings WHERE id=1),?,?,?,?,?)
 ON CONFLICT(source_id,uid) DO NOTHING`, sourceID, e.UID, e.At, level, message)
	if err != nil {
		return err
	}
	count, err := inserted.RowsAffected()
	if err != nil || count == 0 {
		return err
	}
	if e.Kube != nil {
		logID, err := inserted.LastInsertId()
		if err != nil {
			return err
		}
		raw, err := json.Marshal(e.Kube)
		if err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO kube_records(log_id,origin,event) VALUES(?,?,?)", logID, string(raw), e.Kube.Event); err != nil {
			return err
		}
	}
	severity := rules.decide(level, e.Message, p.Threshold)
	switch severity {
	case "excluded", "filtered":
		logID, err := inserted.LastInsertId()
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO log_exclusions(log_id,reason) VALUES(?,?)", logID, severity)
		return err
	case "none", "threshold":
		return nil
	}
	fp := digest(severity + "\n" + strings.TrimSpace(message))
	return raise(tx, sourceID, p, fp, severity, message, e.At, e.At, 1)
}

func (s *Server) ingest(w http.ResponseWriter, r *http.Request) {
	id := s.agentID(w, r)
	if id == 0 {
		return
	}
	var b model.Batch
	if !parse(w, r, &b) {
		return
	}
	if b.To > now()+minute {
		w.Header().Set("X-Logscope-Reject", "clock")
		fail(w, 400, "Paket zamanı merkezden bir dakikadan fazla ileride. Ajanın saatini kontrol edin.")
		return
	}
	if b.From < 1 || b.To <= b.From || b.To-b.From > 3600000 || len(b.Events) > 2000 {
		w.Header().Set("X-Logscope-Reject", "window")
		fail(w, 400, "Okuma aralığı veya paket boyutu hatalı.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	if !validAgentTx(w, r, tx, id) {
		return
	}
	var rule, kind, key string
	var cursor, since, replacement int64
	err = tx.QueryRow(`SELECT rule,cursor,since,kind,key,
 coalesce((SELECT max(id) FROM docker_replacements WHERE source_id=sources.id),0)
 FROM sources WHERE id=? AND agent_id=? AND tracked=1 AND (present=1 OR ?>0)`, b.SourceID, id, b.Since).Scan(&rule, &cursor, &since, &kind, &key, &replacement)
	// Legacy agents omit dockerKey. Updated agents also bind retries to the physical ID.
	if err == sql.ErrNoRows || err == nil && (cursor != b.From ||
		b.Since != 0 && (b.Since != since || kind == "docker" && b.DockerKey == "") ||
		b.DockerKey != "" && (kind != "docker" || b.DockerKey != key)) {
		fail(w, 409, "Takip ayarlarını veya okuma konumunu yenileyin.")
		return
	}
	if failed(w, err) {
		return
	}
	p, err := loadPolicy(tx, b.SourceID)
	if failed(w, err) {
		return
	}
	var rules ruleSet
	var mask masker
	if len(b.Events) > 0 {
		m, err := loadMask(tx)
		if failed(w, err) {
			return
		}
		mask, err = m.compile()
		if failed(w, err) {
			return
		}
		rules, err = loadRules(tx, b.SourceID, rule)
		if failed(w, err) {
			return
		}
	}
	var kube model.KubeResource
	if kind == model.Kubernetes {
		var data string
		if failed(w, tx.QueryRow("SELECT resource FROM kube_sources WHERE source_id=?", b.SourceID).Scan(&data)) || failed(w, json.Unmarshal([]byte(data), &kube)) {
			return
		}
	}
	prefix := ""
	if replacement != 0 {
		prefix = "docker:" + strconv.FormatInt(replacement, 10) + ":"
	}
	for index, event := range b.Events {
		if (event.Kube != nil) != (kind == model.Kubernetes) || event.Kube != nil && !event.Kube.Matches(kube) || event.UID == "" || len(event.UID) > 1024 || event.At < b.From || event.At >= b.To || len(event.Level) > 32 {
			w.Header().Set("X-Logscope-Reject", "event")
			w.Header().Set("X-Logscope-Index", strconv.Itoa(index))
			fail(w, 400, "Geçersiz log kaydı. Sıra "+strconv.Itoa(index+1)+". Kaynak kimliğini, zamanı ve seviyeyi kontrol edin.")
			return
		}
		event.UID = prefix + event.UID
		if failed(w, store(tx, b.SourceID, rules, p, mask, event)) {
			return
		}
	}
	if !b.Partial {
		if failed(w, windowAlarm(tx, b.SourceID, b.From, b.To, since, p)) || failed(w, recoverAlarms(tx, b.SourceID, since, b.To, p)) {
			return
		}
		_, err = tx.Exec("UPDATE sources SET cursor=?,issue='' WHERE id=?", b.To, b.SourceID)
		if failed(w, err) {
			return
		}
	}
	if !failed(w, recordContact(tx, id, now())) && !failed(w, tx.Commit()) {
		if len(b.Events) > 0 {
			s.wakeStreams()
		}
		respond(w, object{"ok": true})
	}
}
