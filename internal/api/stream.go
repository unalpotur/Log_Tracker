package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Subscribers share a wake-up signal, never a queue of log contents. The
// database is the source of truth, including for slow or reconnecting clients.
func (s *Server) wakeStreams() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logUpdates != nil {
		close(s.logUpdates)
		s.logUpdates = make(chan struct{})
	}
}

// StopStreams releases idle HTTP handlers during graceful shutdown.
func (s *Server) StopStreams() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.logUpdates != nil {
		close(s.logUpdates)
		s.logUpdates = nil
	}
}

type logFrame struct {
	Rows  []logRow `json:"rows"`
	Reset bool     `json:"reset"`
	More  bool     `json:"more"`
}

// A negative cursor requests the latest page. A cursor beyond the database
// end (e.g. after restoring a backup) also starts a fresh snapshot.
func (s *Server) logFrame(r *http.Request, after int64) (logFrame, int64, error) {
	ctx := r.Context()
	var high int64
	watermark := "SELECT coalesce(max(id),0) FROM logs"
	if scope := agentScope(ctx, "s.agent_id"); scope != "" {
		// Restrict the checkpoint too, even when the filter returns no rows.
		watermark = `SELECT coalesce(max((SELECT max(id) FROM logs WHERE source_id=s.id)),0)
 FROM sources s WHERE 1=1` + scope
	}
	if err := s.db.QueryRowContext(ctx, watermark).Scan(&high); err != nil {
		return logFrame{}, after, err
	}
	frame := logFrame{Rows: []logRow{}, Reset: after < 0 || after > high}
	if after == high {
		return frame, high, nil
	}
	where, args := logFilter(r)
	// Bound the query by the watermark even if another batch commits between
	// these two statements. No transaction is held while writing to the client.
	where += " AND x.id<=?"
	args = append(args, high)
	if frame.Reset {
		where += " ORDER BY x.id DESC"
	} else {
		where += " AND x.id>? ORDER BY x.id ASC"
		args = append(args, after)
	}
	rows, err := s.readLogs(ctx, where, args, true)
	if err != nil {
		return logFrame{}, after, err
	}
	frame.Rows = rows[:min(len(rows), pageSize)]
	if frame.Reset {
		slices.Reverse(frame.Rows)
	} else if len(rows) > pageSize {
		frame.More = true
		high = frame.Rows[pageSize-1].ID
	}
	return frame, high, nil
}

func streamCursor(r *http.Request) (int64, bool) {
	q := r.URL.Query()
	for _, key := range []string{"agent", "source"} {
		if raw := q.Get(key); raw != "" {
			if id, err := strconv.ParseInt(raw, 10, 64); err != nil || id < 1 {
				return 0, false
			}
		}
	}
	if level := q.Get("level"); level != "" && !validLevel(level) {
		return 0, false
	}
	if len(q.Get("q")) > 1024 || q.Has("before") || q.Has("from") || q.Has("to") || q.Has("id") {
		return 0, false
	}
	raw := r.Header.Get("Last-Event-ID")
	if raw == "" {
		if !q.Has("after") {
			return -1, true
		}
		raw = q.Get("after")
	}
	cursor, err := strconv.ParseInt(raw, 10, 64)
	return cursor, err == nil && cursor >= 0
}

func (s *Server) streamLogs(w http.ResponseWriter, r *http.Request) {
	after, ok := streamCursor(r)
	if !ok {
		fail(w, 400, "Canlı akış filtresi veya başlangıç konumu geçersiz.")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("X-Accel-Buffering", "no")
	if r.Method == http.MethodHead {
		return
	}
	ctrl := http.NewResponseController(w)
	write := func(content string) bool {
		// Refresh only this stream's write timeout, bounding slow readers.
		_ = ctrl.SetWriteDeadline(time.Now().Add(20 * time.Second))
		_, err := fmt.Fprint(w, content)
		return err == nil && ctrl.Flush() == nil
	}
	var lastWrite time.Time
	for {
		// Subscribe before reading: even a commit during the query or flush
		// will wake this reader. Never hold the mutex across I/O.
		s.mu.Lock()
		changed := s.logUpdates
		s.mu.Unlock()
		if changed == nil || r.Context().Err() != nil {
			return
		}
		frame, next, err := s.logFrame(r, after)
		if err != nil {
			if lastWrite.IsZero() && r.Context().Err() == nil {
				failed(w, err)
			}
			return
		}
		if !s.authorized(r) {
			write("event: signedout\ndata: {}\n\n")
			return
		}
		after = next
		// Send a checkpoint on open and at least every ten seconds, even
		// for empty filters. EventSource can resume from its Last-Event-ID.
		if len(frame.Rows) > 0 || frame.Reset || time.Since(lastWrite) >= 10*time.Second {
			payload, err := json.Marshal(frame)
			if err != nil || !write(fmt.Sprintf("id: %d\ndata: %s\n\n", next, payload)) {
				return
			}
			lastWrite = time.Now()
		}
		if frame.More {
			continue
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-time.After(time.Until(lastWrite.Add(10 * time.Second))):
		}
	}
}
