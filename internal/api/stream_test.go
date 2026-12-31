package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
)

func (f *fixture) openStream(query, lastID string) *bufio.Reader {
	f.t.Helper()
	ctx, cancel := context.WithTimeout(f.t.Context(), 6*time.Second)
	f.t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, "GET", f.h.URL+"/api/v1/logs/stream"+query, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	res, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { res.Body.Close() })
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") || res.Header.Get("Cache-Control") != "no-store" {
		f.t.Fatalf("stream %s, headers %v", res.Status, res.Header)
	}
	return bufio.NewReader(res.Body)
}

func readFrame(t *testing.T, input *bufio.Reader) (int64, logFrame) {
	t.Helper()
	read := func() string {
		t.Helper()
		line, err := input.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSuffix(line, "\n")
	}
	cursor, err := strconv.ParseInt(strings.TrimPrefix(read(), "id: "), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	var frame logFrame
	if err := json.Unmarshal([]byte(strings.TrimPrefix(read(), "data: ")), &frame); err != nil {
		t.Fatal(err)
	}
	if read() != "" || frame.Rows == nil {
		t.Fatal("invalid event frame")
	}
	return cursor, frame
}

func nextFrame(t *testing.T, input *bufio.Reader, id int64, size int, reset, more bool) []logRow {
	t.Helper()
	got, frame := readFrame(t, input)
	if got != id {
		t.Fatalf("checkpoint %d, want %d", got, id)
	}
	if frame.Reset != reset || frame.More != more || len(frame.Rows) != size {
		t.Fatalf("frame: reset=%v more=%v rows=%d", frame.Reset, frame.More, len(frame.Rows))
	}
	return frame.Rows
}

func TestStreamCommitsFiltersAndLogout(t *testing.T) {
	f := start(t, ":memory:")
	f.call("GET", "logs/stream", nil, "", 401, nil)
	base := now() - minute
	key := watchForTest(t, f, base)
	for _, bad := range []string{"after=abc", "after=-1", "after=", "after=99999999999999999999999", "agent=abc", "source=-1", "level=unknown", "before=13", "from=1", "id=2", "q=" + strings.Repeat("x", 1025)} {
		f.call("GET", "logs/stream?"+bad, nil, "", 400, nil)
	}
	f.call("GET", "logs?id=x", nil, "", 400, nil)
	f.call("PATCH", "sources/1", object{"rules": checkoutRules()}, "", 200, nil)
	all := f.openStream("", "")
	filtered := f.openStream("?agent=1&source=1&level=error&q=PROBE", "")
	nextFrame(t, all, 0, 0, true, false)
	nextFrame(t, filtered, 0, 0, true, false)
	b := model.Batch{SourceID: 1, From: base, To: base + 100, Partial: true, Events: []model.Event{
		{UID: "info", At: base + 90, Message: "INFO probe"},
		{UID: "other", At: base + 20, Message: "ERROR unrelated"},
		{UID: "bad", At: base + 100, Message: "ERROR probe must roll back"},
	}}
	f.call("POST", "agent/batch", b, key, 400, nil)
	b.Events = b.Events[:2]
	f.call("POST", "agent/batch", b, key, 200, nil)
	rows := nextFrame(t, all, 2, 2, false, false)
	if rows[0].ID != 1 || rows[1].ID != 2 || rows[0].Time <= rows[1].Time {
		t.Fatal("stream must follow insertion order")
	}
	b.Partial = false
	msg := "ERROR probe\n\nid: 9\ndata: test \"ş\""
	b.Events = append(b.Events, model.Event{UID: "err", At: base, Message: msg})
	f.call("POST", "agent/batch", b, key, 200, nil)
	for _, stream := range []*bufio.Reader{all, filtered} {
		row := nextFrame(t, stream, 3, 1, false, false)[0]
		if row.ID != 3 || row.AgentID != 1 || row.SourceID != 1 || row.Message != msg || row.Exclusion != "excluded" {
			t.Fatal(row)
		}
	}
	f.call("POST", "logout", object{}, "", 200, nil)
	for _, stream := range []*bufio.Reader{all, filtered} {
		remaining, err := io.ReadAll(stream)
		if err != nil || string(remaining) != "event: signedout\ndata: {}\n\n" {
			t.Fatalf("logout: %q %v", remaining, err)
		}
	}
	f.call("GET", "logs/stream", nil, "", 401, nil)
}

func TestStreamSnapshotResumeAndShutdown(t *testing.T) {
	f := start(t, ":memory:")
	base := now() - minute
	token := watchForTest(t, f, base)
	b := model.Batch{SourceID: 1, From: base, To: base + 1000}
	for id := 1; id <= 253; id++ {
		b.Events = append(b.Events, model.Event{UID: strconv.Itoa(id), At: base, Message: fmt.Sprintf("row-%d", id)})
	}
	f.call("POST", "agent/batch", b, token, 200, nil)
	// The initial tail is bounded. A reconnect must replay all missing pages,
	// not just the newest hundred, including a valid zero checkpoint.
	snapshot := f.openStream("", "")
	tail := nextFrame(t, snapshot, 253, 100, true, false)
	if tail[0].ID != 154 || tail[99].ID != 253 {
		t.Fatal("wrong snapshot range")
	}
	resume := f.openStream("?after=240", "0")
	var seen []logRow
	seen = append(seen, nextFrame(t, resume, 100, 100, false, true)...)
	seen = append(seen, nextFrame(t, resume, 200, 100, false, true)...)
	seen = append(seen, nextFrame(t, resume, 253, 53, false, false)...)
	for i, row := range seen {
		if row.ID != int64(i+1) {
			t.Fatalf("index %d has id %d", i, row.ID)
		}
	}
	nextFrame(t, f.openStream("?after=251", ""), 253, 2, false, false)
	nextFrame(t, f.openStream("?after=500", ""), 253, 100, true, false)
	nextFrame(t, f.openStream("?source=2", ""), 253, 0, true, false)
	nextFrame(t, f.openStream("?agent=2&after=20", ""), 253, 0, false, false)
	f.s.StopStreams()
	f.s.StopStreams()
	if _, err := snapshot.ReadByte(); err != io.EOF {
		t.Fatalf("shutdown stream: %v", err)
	}
}

func TestStreamPreviewPreservesDetails(t *testing.T) {
	f := start(t, ":memory:")
	base := now() - minute
	token := watchForTest(t, f, base)
	txt := strings.Repeat("x", previewBytes-1) + "şifre sample"
	b := model.Batch{SourceID: 1, From: base, To: base + 1, Events: []model.Event{
		{UID: "long", At: base, Message: txt},
		{UID: "next", At: base, Message: ""},
	}}
	f.call("POST", "agent/batch", b, token, 200, nil)
	if nextFrame(t, f.openStream("", ""), 2, 2, true, false)[1].Message != "" {
		t.Fatal("empty lines must not break the stream")
	}
	row := nextFrame(t, f.openStream("?q=sample", ""), 2, 1, true, false)[0]
	if row.ID != 1 || !row.Truncated || row.Message != txt[:previewBytes-1] {
		t.Fatal("incorrect UTF-8 preview")
	}
	var page struct{ Rows []logRow }
	f.call("GET", "logs?id=1", nil, "", 200, &page)
	if len(page.Rows) != 1 || page.Rows[0].Truncated || page.Rows[0].Message != txt {
		t.Fatal("expected full log and no adjacent rows")
	}
}
