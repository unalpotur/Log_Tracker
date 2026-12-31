package collector

import (
	"encoding/json"
	"logscope/internal/model"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlongLineKeepsNext(t *testing.T) {
	big := strings.Repeat("x", 3<<20)
	stamp := "2025-01-01T00:00:00Z "
	for _, test := range []struct{ kind, raw string }{
		{"docker", stamp + big + "\n" + stamp + "next"},
		{"service", `{"MESSAGE":"` + big + `","__CURSOR":"abc","__REALTIME_TIMESTAMP":"123000"}` + "\n" + `{"MESSAGE":"next","__CURSOR":"def","__REALTIME_TIMESTAMP":"124000"}`},
		{"service", `{"__CURSOR":"abc","MESSAGE":[` + strings.Repeat("77,", 1<<20) + `77],"__REALTIME_TIMESTAMP":"123000"}` + "\n" + `{"MESSAGE":"next","__CURSOR":"def","__REALTIME_TIMESTAMP":"124000"}`},
	} {
		var events []model.Event
		err := scan(strings.NewReader(test.raw), model.Watch{Kind: test.kind}, 1<<55, func(e model.Event) error { events = append(events, e); return nil })
		if err != nil || len(events) != 2 || !strings.HasSuffix(events[0].Message, cutMark) || events[1].Message != "next" || len(events[0].Message) > 1<<20 {
			t.Fatalf("%s: %d events, err %v", test.kind, len(events), err)
		}
	}
}

func TestQueueRejectsOnlyIdentifiedRecord(t *testing.T) {
	var got []model.Batch
	var clock bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b model.Batch
		if err := json.NewDecoder(r.Body).Decode(&b); err != nil {
			t.Error(err)
		}
		if clock {
			w.Header().Set("X-Logscope-Reject", "clock")
			w.WriteHeader(400)
			return
		}
		if len(b.Events) == 2 {
			w.Header().Set("X-Logscope-Reject", "event")
			w.Header().Set("X-Logscope-Index", "0")
			w.WriteHeader(400)
			return
		}
		got = append(got, b)
	}))
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "queue")
	c := queueClient(t, srv.URL, "a")
	if err := c.EnableQueue(dir, 8<<20); err != nil {
		t.Fatal(err)
	}
	w := model.Watch{ID: 1, Kind: "service", Key: "app.service", Since: 1, From: 1}
	if err := c.queue.reconcile([]model.Watch{w}); err != nil {
		t.Fatal(err)
	}
	b := model.Batch{Since: 1, From: 1, To: 2, SourceID: 1, Events: []model.Event{{Message: "keep-private"}, {UID: "ok"}}}
	if err := c.queue.put(b, ""); err != nil {
		t.Fatal(err)
	}
	if err := c.queue.put(model.Batch{Since: 1, From: 2, To: 3, SourceID: 1}, ""); err != nil {
		t.Fatal(err)
	}
	clock = true
	for range 4 {
		if err := c.drain(t.Context(), w); err == nil || !strings.Contains(err.Error(), "saati") {
			t.Fatal(err)
		}
	}
	clock = false
	for range 2 {
		if !eventRejected(c.drain(t.Context(), w)) {
			t.Fatal("expected permanent error")
		}
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	c = queueClient(t, srv.URL, "a")
	if err := c.EnableQueue(dir, 8<<20); err != nil {
		t.Fatal(err)
	}
	if err := c.drain(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	report, err := c.queue.report()
	if err != nil || report.Rejected != 1 || report.Batches != 0 || report.Bytes != 0 || report.Events != 0 || len(got) != 2 || len(got[0].Events) != 1 || got[0].Events[0].UID != "ok" || got[1].To != 3 {
		t.Fatal(report, err, len(got))
	}
	var raw []byte
	if err = c.queue.db.QueryRow("SELECT data FROM rejected").Scan(&raw); err != nil || strings.Contains(string(raw), "keep-private") {
		t.Fatal("exposed data", err)
	}
	plain, err := c.queue.cipher.Open(nil, nil, raw, nil)
	if err != nil || !strings.Contains(string(plain), "keep-private") {
		t.Fatal("unrecoverable rejection", err)
	}
}
