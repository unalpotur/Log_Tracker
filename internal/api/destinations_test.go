package api

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func TestNamedDestinationIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.db")
	f := start(t, path)
	at := now() - minute
	key := watchForTest(t, f, at)
	cfg := notify.Config{Enabled: true, URL: "https://example.org/original"}
	f.call("PUT", "notifications/webhook", cfg, "", 200, nil)
	add := func(name string) string {
		var saved struct{ ID string }
		input := object{"kind": "webhook", "name": name, "config": notify.Config{Enabled: true, URL: "https://example.org/private-" + name, SigningKey: strings.Repeat("s", 32)}}
		f.call("POST", "notifications/targets", input, "", 200, &saved)
		f.call("POST", "notifications/targets", input, "", 409, nil)
		return saved.ID
	}
	a, b := add("a"), add("b")
	batch := func(n int64) {
		from := at + n
		f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: from, To: from + 1, Events: []model.Event{{UID: fmt.Sprint(n), At: from, Message: fmt.Sprintf("ERROR issue %d", n)}}}, key, 200, nil)
	}
	batch(0)
	if f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("new target was not restricted")
	}
	f.call("PUT", "notifications/"+a+"/routing", routingPolicy{Version: 1, Mode: "filtered", Rules: []routingRule{{Scope: "agent", AgentID: 1, Types: []string{"error"}}}}, "", 200, nil)
	batch(1)
	if f.n("SELECT count(*) FROM deliveries WHERE channel='webhook'") != 2 || f.n("SELECT count(*) FROM deliveries WHERE channel='"+a+"'") != 1 || f.n("SELECT count(*) FROM deliveries WHERE channel='"+b+"'") != 0 {
		t.Fatal("wrong target")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	var response object
	f.call("GET", "notifications", nil, "", 200, &response)
	if strings.Contains(fmt.Sprint(response), "private-") || strings.Contains(fmt.Sprint(response), strings.Repeat("s", 32)) {
		t.Fatal("secret exposed")
	}
	f.call("DELETE", "notifications/"+b, nil, "", 200, nil)
	f.call("PUT", "notifications/"+b, cfg, "", 404, nil)
	sink := &fixtureSender{}
	f.s.sender = sink
	for range 3 {
		if ok, err := f.s.dispatch(t.Context(), "webhook"); err != nil || !ok {
			t.Fatal(err, ok)
		}
	}
	if len(sink.events) != 3 {
		t.Fatal(sink.events)
	}
	if f.n("SELECT count(*) FROM deliveries WHERE state='sent'") != 3 {
		t.Fatal("pending lost after restart")
	}
}
func TestTelegramBurstAndRateLimit(t *testing.T) {
	f := start(t, ":memory:")
	f.s.publicURL = "https://logs.example.org"
	at := now() - minute
	key := watchForTest(t, f, at)
	f.call("PUT", "notifications/telegram", notify.Config{Enabled: true, Token: "123456:" + strings.Repeat("z", 30), Chat: "1234"}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: at, To: at + 1}
	for i, msg := range []string{"ERROR one", "FATAL two", "ERROR three"} {
		b.Events = append(b.Events, model.Event{UID: fmt.Sprint(i), At: at, Message: msg})
	}
	f.call("POST", "agent/batch", b, key, 200, nil)
	sender := &fixtureSender{err: notify.RetryAfter{Seconds: 47}}
	f.s.sender = sender
	start := now()
	if ok, err := f.s.dispatch(t.Context(), "telegram"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if len(sender.events) != 1 || sender.events[0].Summary != 3 || sender.events[0].Critical != 1 {
		t.Fatal(sender.events)
	}
	if e := sender.events[0]; e.Link != "https://logs.example.org/#alarms?state=all" || len(e.Sources) != 1 || e.Sources[0] != "pilot / application" {
		t.Fatal(e)
	}
	if f.n("SELECT min(next_at) FROM deliveries") < int(start+47000) || f.n("SELECT count(*) FROM deliveries WHERE state='pending' AND attempts=0") != 3 {
		t.Fatal("retry not durable")
	}
	if ok, err := f.s.dispatch(t.Context(), "telegram"); ok || err != nil {
		t.Fatal("sent early")
	}
	if _, err := f.s.db.Exec("UPDATE deliveries SET next_at=0; UPDATE notification_targets SET blocked_until=0"); err != nil {
		t.Fatal(err)
	}
	sender.err = nil
	if ok, err := f.s.dispatch(t.Context(), "telegram"); !ok || err != nil || f.n("SELECT count(*) FROM deliveries WHERE state='sent'") != 3 {
		t.Fatal("summary not acknowledged", ok, err)
	}
}
