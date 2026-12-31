package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"logscope/internal/collector"
	"logscope/internal/model"
)

type queueReader struct {
	sources []model.Source
	reads   []model.Watch
	count   int
}

func (r *queueReader) Discover(context.Context) model.Inventory {
	return model.Inventory{Host: "test-host", Sources: r.sources}
}
func (r *queueReader) Read(_ context.Context, w model.Watch, to int64, emit func(model.Event) error) error {
	r.reads = append(r.reads, w)
	for i := 0; i < r.count; i++ {
		if err := emit(model.Event{At: w.From, UID: fmt.Sprintf("%d-%d", w.From, i), Message: "ERROR queue-probe-private"}); err != nil {
			return err
		}
	}
	return nil
}

// Simulate an unreachable center or lose one success response *after* its
// transaction commits. The real API, authorization and batch logic still run.
type queueLink struct {
	url       string
	status    atomic.Int32
	loseBatch atomic.Int32
}

func (f *fixture) queueLink() *queueLink {
	l := &queueLink{}
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if code := l.status.Load(); code != 0 {
			w.WriteHeader(int(code))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/batch") && l.loseBatch.Load() > 0 && l.loseBatch.Add(-1) == 0 {
			response := httptest.NewRecorder()
			f.h.Config.Handler.ServeHTTP(response, r)
			if response.Code != 200 {
				f.t.Errorf("batch rejected before simulated outage: %d", response.Code)
			}
			w.WriteHeader(503)
			return
		}
		f.h.Config.Handler.ServeHTTP(w, r)
	}))
	f.t.Cleanup(h.Close)
	l.url = h.URL
	return l
}

func (l *queueLink) client(t *testing.T, dir, key string, r collector.SourceReader) *collector.Client {
	t.Helper()
	c, err := collector.New(l.url, key, r)
	if err != nil {
		t.Fatal(err)
	}
	if err = c.EnableQueue(dir, 8<<20); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

func cycle(t *testing.T, c *collector.Client, offline bool) {
	t.Helper()
	if err := c.Once(t.Context()); (err != nil) != offline {
		t.Fatalf("offline=%v, err=%v", offline, err)
	}
}

func (f *fixture) queueStatus() *model.QueueReport {
	var out struct {
		Agents []struct{ Queue *model.QueueReport }
	}
	f.call("GET", "overview", nil, "", 200, &out)
	return out.Agents[0].Queue
}

func queuedService(t *testing.T) (*fixture, *queueLink, *queueReader, string, string, *collector.Client) {
	t.Helper()
	root := t.TempDir()
	f := start(t, filepath.Join(root, "center.db"))
	f.login()
	key := f.register("test")
	link := f.queueLink()
	r := &queueReader{sources: []model.Source{{Kind: "service", Key: "test.service", Name: "Test", State: "running"}}}
	dir := filepath.Join(root, "spool")
	c := link.client(t, dir, key, r)
	cycle(t, c, false)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	from := now() - 5*hour
	f.exec("UPDATE sources SET since=?,cursor=?", from, from)
	cycle(t, c, false)
	if len(r.reads) != 1 {
		t.Fatal("no initial read")
	}
	return f, link, r, dir, key, c
}

func TestQueueRestartAndLostAck(t *testing.T) {
	for _, lost := range []int32{1, 2} {
		t.Run(fmt.Sprint(lost), func(t *testing.T) {
			f, l, r, dir, key, c := queuedService(t)
			l.status.Store(503)
			r.count = 501
			cycle(t, c, true)
			r.count = 1
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(filepath.Join(dir, "queue.db"))
			if err != nil || bytes.Contains(data, []byte("queue-probe-private")) || bytes.Contains(data, []byte(key)) {
				t.Fatal("plaintext in queue", err)
			}
			c = l.client(t, dir, key, r)
			cycle(t, c, true)
			if len(r.reads) != 3 || r.reads[2].From != r.reads[1].From+hour || r.reads[2].JournalCursor != fmt.Sprintf("%d-500", r.reads[1].From) || f.n("SELECT count(*) FROM logs") != 0 {
				t.Fatal(r.reads)
			}
			// Simulate rotation: no local source can be read again.
			r.sources = nil
			l.status.Store(0)
			l.loseBatch.Store(lost)
			cycle(t, c, false)
			q := f.queueStatus()
			if q == nil || q.Batches != 3 || q.Events != 502 || q.Bytes < 1 || q.ReportedAt < q.Oldest || q.Full {
				t.Fatal(q)
			}
			cycle(t, c, false)
			cycle(t, c, false)
			if f.n("SELECT count(*) FROM logs") != 502 || f.n("SELECT sum(occurrences) FROM alarms WHERE category='log'") != 502 || len(r.reads) != 3 || f.queueStatus().Batches != 0 {
				t.Fatal("loss, duplicate, or pending batch")
			}
			f.snapshot(key)
			if f.queueStatus() != nil {
				t.Fatal("legacy sync left stale queue state")
			}
		})
	}
}

func TestQueueRevocationAndNewTracking(t *testing.T) {
	f, l, r, dir, key, c := queuedService(t)
	l.status.Store(503)
	r.count = 2
	cycle(t, c, true)
	l.status.Store(401)
	cycle(t, c, true)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c = l.client(t, dir, key, r)
	l.status.Store(503)
	cycle(t, c, true)
	if len(r.reads) != 2 {
		t.Fatal("kept reading after authorization failed")
	}
	f.call("PATCH", "sources/1", object{"tracked": false}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	l.status.Store(0)
	r.count = 0
	cycle(t, c, false)
	cycle(t, c, false)
	if f.n("SELECT count(*) FROM logs") != 0 || f.queueStatus().Bytes != 0 {
		t.Fatal("replayed data outside original watch")
	}
	cursor := int64(f.n("SELECT cursor FROM sources LIMIT 1"))
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, Since: cursor - 1, From: cursor, To: cursor + 1}, key, 409, nil)
	f.call("POST", "agent/sync", model.Inventory{Host: "box", Queue: &model.QueueReport{Bytes: -1, Limit: 8 << 20}}, key, 400, nil)
}

func TestQueueDockerRebindAfterDrain(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("test")
	l := f.queueLink()
	r := &queueReader{sources: []model.Source{dockerItem("old", "face-engine", "project")}}
	c := l.client(t, filepath.Join(t.TempDir(), "queue"), key, r)
	cycle(t, c, false)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	from := now() - 5*hour
	f.exec("UPDATE sources SET since=?,cursor=?", from, from)
	cycle(t, c, false)
	r.count = 1
	l.status.Store(503)
	cycle(t, c, true)
	r.sources = []model.Source{dockerItem("next", "new-face-engine", "project")}
	cycle(t, c, true)
	if len(r.reads) != 2 {
		t.Fatal("collected replacement before confirmation")
	}
	l.status.Store(0)
	cycle(t, c, false)
	if f.n("SELECT count(*) FROM sources WHERE id=1 AND key='old' AND present=0") != 1 || f.n("SELECT count(*) FROM logs WHERE source_id=1") != 1 || len(f.queueStatus().PendingDocker) != 0 {
		t.Fatal("old container not drained")
	}
	cycle(t, c, false)
	if f.n("SELECT count(*) FROM sources WHERE id=1 AND key='next'") != 1 || f.n("SELECT count(*) FROM logs WHERE source_id=1") != 2 || f.n("SELECT count(*) FROM alarms WHERE category='container_down'") != 0 {
		t.Fatal("replacement failed")
	}
}

func TestQueueThreeDayReplay(t *testing.T) {
	f, l, r, _, _, c := queuedService(t)
	// Advance 72 consecutive one-hour windows without relying on wall-clock sleeps.
	from := now() - 74*hour
	f.exec("UPDATE sources SET since=?,cursor=?", from, from)
	cycle(t, c, false)
	r.count = 1
	l.status.Store(503)
	for range 72 {
		cycle(t, c, true)
	}
	r.sources = nil
	l.status.Store(0)
	cycle(t, c, false)
	if f.queueStatus().Batches != 72 || f.n("SELECT count(*) FROM logs") != 64 {
		t.Fatal("expected a bounded first replay")
	}
	cycle(t, c, false)
	cycle(t, c, false)
	if f.queueStatus().Bytes != 0 || f.n("SELECT count(*) FROM logs") != 72 || int64(f.n("SELECT cursor FROM sources WHERE id=1")) != from+73*hour {
		t.Fatal("three-day backlog did not drain")
	}
}
