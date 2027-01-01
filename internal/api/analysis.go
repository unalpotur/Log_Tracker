package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"logscope/internal/model"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"logscope/internal/analysis"
)

func (s *Server) analyzeLog(w http.ResponseWriter, r *http.Request)   { s.analyze(w, r, false) }
func (s *Server) analyzeAlarm(w http.ResponseWriter, r *http.Request) { s.analyze(w, r, true) }

func (s *Server) analysisSettings(w http.ResponseWriter, r *http.Request) {
	var change *analysis.Selection
	if r.Method == http.MethodPut {
		if s.demo {
			fail(w, 403, "Demoda model ayarları değiştirilemez.")
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		change = new(analysis.Selection)
		if !parse(w, r, change) {
			return
		}
		if !change.Valid() {
			fail(w, 400, "Geçerli bir çalışma modu, model ve ayar sürümü gerekli.")
			return
		}
	}
	status, err := s.analyzer.Runtime(r.Context(), change)
	switch {
	case err == nil:
		if change != nil {
			s.recordAudit(changeEvent(r, 0, change.Model, "Çalışma modu "+strings.ToUpper(change.Mode)))
		}
		respond(w, status)
	case errors.Is(err, analysis.ErrConflict):
		fail(w, 409, "Ayar değişti veya bir analiz sürüyor. Durumu yenileyip tekrar deneyin.")
	case errors.Is(err, analysis.ErrSelection):
		fail(w, 400, "Seçilen yerel model bulunamadı.")
	case change == nil:
		respond(w, analysis.Runtime{State: "unavailable"})
	default:
		fail(w, 503, "Model ayarları kaydedilemedi. Yerel model yöneticisini kontrol edin.")
	}
}

func (s *Server) testAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.demo {
		fail(w, 403, "Demoda model denemesi yapılamaz.")
		return
	}
	if !emptyAnalysisRequest(w, r) {
		return
	}
	// The test uses no archive, agent identifiers, user text or real credentials.
	out := s.analyzer.Explain(r.Context(), analysis.Input{Category: "record", Kind: "service", Level: "error", Message: "Database connection limit exceeded", At: now(), Count: 1, Nearby: []analysis.Line{}})
	if r.Context().Err() == nil {
		respond(w, out)
	}
}

func emptyAnalysisRequest(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var input map[string]json.RawMessage
	if !parse(w, r, &input) {
		return false
	}
	if input == nil || len(input) != 0 {
		fail(w, 400, "Analiz için boş JSON nesnesi gerekli.")
		return false
	}
	return true
}

func (s *Server) analyze(w http.ResponseWriter, r *http.Request, alarm bool) {
	if !emptyAnalysisRequest(w, r) {
		return
	}
	id := number(r.PathValue("id"))
	if id < 1 {
		fail(w, 404, "Kayıt bulunamadı.")
		return
	}
	event, mask, err := s.analysisInput(r.Context(), id, alarm)
	if failed(w, err) {
		return
	}
	// The SQLite read transaction is released before any model I/O.
	result := s.analyzer.Explain(r.Context(), event)
	if r.Context().Err() != nil {
		return
	}
	if !s.authorized(r) {
		fail(w, 401, "Oturum sona erdi.")
		return
	}
	result.Cause = redactAnalysis(mask, result.Cause, 300)
	respond(w, result)
}

var privateBlock = regexp.MustCompile(`(?is)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----.*?(?:-----END [A-Z0-9 ]*PRIVATE KEY-----|$)`)
var cookieLine = regexp.MustCompile(`(?im)\b(?:set-)?cookie\s*[:=][^\r\n]*`)
var extraSecrets = valuePattern(`session(?:[-_]?id)?|private[-_]?key|access[-_]?key|signature|credentials|(?:set-)?cookie`)

func redactAnalysis(mask masker, text string, limit int) string {
	text = privateBlock.ReplaceAllString(text, "***")
	text = cookieLine.ReplaceAllString(text, "***")
	text = extraSecrets.ReplaceAllString(text, `$1***`)
	text = strings.Join(strings.Fields(mask.apply(text)), " ")
	if utf8.RuneCountInString(text) > limit {
		text = string([]rune(text)[:limit-1]) + "…"
	}
	return text
}

func (s *Server) analysisInput(ctx context.Context, id int64, alarm bool) (analysis.Input, masker, error) {
	event := analysis.Input{Nearby: []analysis.Line{}}
	var mask masker
	tx, err := s.readers.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return event, mask, err
	}
	defer tx.Rollback()
	var agent, source, skip int64
	// Read enough text to mask across the displayed boundary without copying
	// multi-megabyte log lines into the analysis request.
	q := `SELECT s.agent_id,l.source_id,'record',s.kind,l.level,l.time,1,'',substr(l.message,1,8192)
 FROM logs l JOIN sources s ON s.id=l.source_id WHERE l.id=?` + agentScope(ctx, "s.agent_id")
	if alarm {
		q = `SELECT coalesce(a.agent_id,s.agent_id),coalesce(a.source_id,0),a.category,coalesce(s.kind,'agent'),a.severity,a.last_seen,a.occurrences,a.resolution,substr(a.message,1,8192)
 FROM alarms a LEFT JOIN sources s ON s.id=a.source_id WHERE a.id=?` + agentScope(ctx, "coalesce(a.agent_id,s.agent_id)")
	} else {
		skip = id
	}
	err = tx.QueryRowContext(ctx, q, id).Scan(&agent, &source, &event.Category, &event.Kind, &event.Level, &event.At, &event.Count, &event.Resolution, &event.Message)
	if err != nil {
		return event, mask, err
	}
	cfg, err := loadMask(tx)
	if err != nil {
		return event, mask, err
	}
	// Archive settings can be more permissive, especially for historic rows.
	cfg.Credentials, cfg.Email = true, true
	mask, err = cfg.compile()
	if err != nil {
		return event, mask, err
	}
	alarmMessage := event.Message
	if event.Kind == model.Kubernetes {
		var data, state string
		var r model.KubeResource
		if err = tx.QueryRowContext(ctx, `SELECT k.resource,CASE WHEN s.present=1 THEN s.state ELSE 'unknown' END
        FROM kube_sources k JOIN sources s ON s.id=k.source_id WHERE s.id=?`, source).Scan(&data, &state); err != nil {
			return event, mask, err
		}
		if err = json.Unmarshal([]byte(data), &r); err != nil {
			return event, mask, err
		}
		event.Message = fmt.Sprintf("%s · son durum %s · hazır %d/%d · son 5 dk en fazla %d yeniden başlatma · %s", r.Kind, state, r.Ready, r.Desired, r.RecentRestarts, event.Message)
	}
	event.Message = redactAnalysis(mask, event.Message, 640)
	if source != 0 {
		seen := map[string]bool{redactAnalysis(mask, event.Message, 180): true}
		if event.Kind == model.Kubernetes {
			var l analysis.Line
			err = tx.QueryRowContext(ctx, `SELECT time,level,substr(message,1,8192) FROM logs l JOIN kube_records k ON k.log_id=l.id
                WHERE l.source_id=? AND k.event=1 AND l.id<>? AND l.time BETWEEN ? AND ?
                AND NOT EXISTS(SELECT 1 FROM log_exclusions e WHERE e.log_id=l.id) ORDER BY l.time DESC,l.id DESC LIMIT 1`, source, skip, event.At-2*minute, event.At+minute).Scan(&l.Time, &l.Level, &l.Message)
			if err != nil && err != sql.ErrNoRows {
				return event, mask, err
			}
			if err == nil {
				l.Message = redactAnalysis(mask, l.Message, 180)
				seen[l.Message] = true
				event.Nearby = append(event.Nearby, l)
			}
		}
		for _, before := range []bool{true, false} {
			lines, err := nearby(ctx, tx, mask, seen, source, skip, event.At, before)
			if err != nil {
				return event, mask, err
			}
			event.Nearby = append(event.Nearby, lines[:min(len(lines), 4-len(event.Nearby))]...)
		}
	}
	if alarm {
		// The Kubernetes context prefixed for the model changes with each poll.
		// Compare the original masked alarm text across machines.
		base := event
		if event.Kind == model.Kubernetes {
			base.Message = redactAnalysis(mask, alarmMessage, 640)
		}
		event.Evidence, err = relatedAlarms(ctx, tx, id, agent, source, base, mask)
		if err != nil {
			return event, mask, err
		}
		for _, e := range event.Evidence {
			event.Signals = append(event.Signals, e.Signal)
		}
	}
	return event, mask, tx.Commit()
}

func nearby(ctx context.Context, tx *sql.Tx, mask masker, seen map[string]bool, source, skip, at int64, before bool) ([]analysis.Line, error) {
	// Bound the number of rows examined even for high-volume duplicate bursts.
	start, end, order := at+1, at+minute, "time,id"
	if before {
		start, end, order = at-2*minute, at, "time DESC,id DESC"
	}
	rows, err := tx.QueryContext(ctx, `SELECT time,level,substr(message,1,8192) FROM logs l
 WHERE id IN (SELECT id FROM logs WHERE source_id=? AND time BETWEEN ? AND ? AND id<>? ORDER BY `+order+` LIMIT 12)
 AND NOT EXISTS(SELECT 1 FROM log_exclusions e WHERE e.log_id=l.id) ORDER BY `+order, source, start, end, skip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var lines []analysis.Line
	for rows.Next() {
		var l analysis.Line
		if err = rows.Scan(&l.Time, &l.Level, &l.Message); err != nil {
			return nil, err
		}
		l.Message = redactAnalysis(mask, l.Message, 180)
		if l.Message == "" || seen[l.Message] {
			continue
		}
		seen[l.Message] = true
		lines = append(lines, l)
		if len(lines) == 2 {
			break
		}
	}
	if before {
		slices.Reverse(lines)
	}
	return lines, rows.Err()
}
