package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"logscope/internal/analysis"
)

func (s *Server) analyzeLog(w http.ResponseWriter, r *http.Request)   { s.analyze(w, r, false) }
func (s *Server) analyzeAlarm(w http.ResponseWriter, r *http.Request) { s.analyze(w, r, true) }

func (s *Server) analyze(w http.ResponseWriter, r *http.Request, alarm bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var input map[string]json.RawMessage
	if !parse(w, r, &input) {
		return
	}
	if input == nil || len(input) != 0 {
		fail(w, 400, "Analiz yalnızca seçilen arşiv kaydıyla çalışır.")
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
	// The single SQLite connection is released before any model I/O.
	result := s.analyzer.Explain(r.Context(), event)
	if r.Context().Err() != nil {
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
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return event, mask, err
	}
	defer tx.Rollback()
	var source, skip int64
	// Read enough text to mask across the displayed boundary without copying
	// multi-megabyte log lines into the analysis request.
	q := `SELECT l.source_id,'record',s.kind,l.level,l.time,1,'',substr(l.message,1,8192)
 FROM logs l JOIN sources s ON s.id=l.source_id WHERE l.id=?`
	if alarm {
		q = `SELECT coalesce(a.source_id,0),a.category,coalesce(s.kind,'agent'),a.severity,a.last_seen,a.occurrences,a.resolution,substr(a.message,1,8192)
 FROM alarms a LEFT JOIN sources s ON s.id=a.source_id WHERE a.id=?`
	} else {
		skip = id
	}
	err = tx.QueryRowContext(ctx, q, id).Scan(&source, &event.Category, &event.Kind, &event.Level, &event.At, &event.Count, &event.Resolution, &event.Message)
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
	event.Message = redactAnalysis(mask, event.Message, 640)
	if source != 0 {
		seen := map[string]bool{redactAnalysis(mask, event.Message, 180): true}
		for _, before := range []bool{true, false} {
			lines, err := nearby(ctx, tx, mask, seen, source, skip, event.At, before)
			if err != nil {
				return event, mask, err
			}
			event.Nearby = append(event.Nearby, lines...)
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
