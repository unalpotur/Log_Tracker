package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
	"logscope/internal/notify"
)

var channels = []string{"telegram", "email", "webhook"}

// Deterministic single-step delivery for tests without background workers.
func (s *Server) dispatch(ctx context.Context, kind string) (bool, error) {
	return s.dispatchTarget(ctx, kind, "")
}

type fixtureSender struct {
	events []notify.Event
	err    error
}

func (d *fixtureSender) Send(ctx context.Context, kind string, c notify.Config, e notify.Event) error {
	d.events = append(d.events, e)
	return d.err
}

func watchForTest(t *testing.T, f *fixture, start int64) string {
	t.Helper()
	f.login()
	key := f.register("pilot")
	f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: []model.Source{{Kind: "service", Key: "app.service", Name: "application"}}}, key, 200, nil)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	if _, err := f.s.db.Exec("UPDATE sources SET cursor=?,since=? WHERE id=1", start, start); err != nil {
		t.Fatal(err)
	}
	return key
}
func (f *fixture) n(query string) int {
	f.t.Helper()
	var n int
	if err := f.s.db.QueryRow(query).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}
func TestThresholdFragmentsAndRecovery(t *testing.T) {
	f := start(t, ":memory:")
	t0 := now() - 12*minute
	token := watchForTest(t, f, t0)
	p := policy{Threshold: 3, Window: 5, Quiet: 2, Repeat: 1}
	f.call("PATCH", "sources/1", object{"policy": p, "rule": "ping"}, "", 200, nil)
	var list []struct {
		Policy policy
		Rule   string
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &list)
	if list[0].Policy != p || list[0].Rule != "ping" {
		t.Fatal(list)
	}
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/webhook"}, "", 200, nil)
	e := func(id string, offset int64) model.Event {
		return model.Event{UID: id, At: t0 + offset, Message: "ERROR " + id}
	}
	b := model.Batch{SourceID: 1, From: t0, To: t0 + 7*minute, Events: []model.Event{e("old", 0), e("a", 6*minute)}}
	f.call("POST", "agent/batch", b, token, 200, nil)
	b.From = b.To
	b.To = t0 + 9*minute
	b.Partial = true
	b.Events = []model.Event{e("c", 8*minute), e("b", 7*minute)}
	f.call("POST", "agent/batch", b, token, 200, nil)
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("premature threshold")
	}
	b.Partial = false
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT occurrences FROM alarms") != 3 || f.n("SELECT count(*) FROM deliveries") != 1 || f.n("SELECT count(*) FROM logs") != 4 {
		t.Fatal("window did not count unique recent records")
	}
	d := &fixtureSender{}
	f.s.sender = d
	drain := func(event string) {
		t.Helper()
		ok, err := f.s.dispatch(t.Context(), "webhook")
		if !ok || err != nil || len(d.events) == 0 || d.events[len(d.events)-1].Event != event {
			t.Fatal(event, ok, err, d.events)
		}
	}
	drain("opened")
	b.From = b.To
	b.To += 3000
	b.Events = []model.Event{e("d", 9*minute)}
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("cooldown")
	}
	if _, err := f.s.db.Exec("UPDATE deliveries SET created=created-65000"); err != nil {
		t.Fatal(err)
	}
	b.From = b.To
	b.To += 3000
	b.Events = []model.Event{e("e", 9*minute+4000)}
	f.call("POST", "agent/batch", b, token, 200, nil)
	drain("reminder")
	if d.events[1].Count != 5 {
		t.Fatal(d.events)
	}
	b.From = b.To
	b.To = t0 + 12*minute
	b.Events = nil
	b.Partial = true
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 {
		t.Fatal("partial reads must not recover alarms")
	}
	b.Partial = false
	f.call("POST", "agent/batch", b, token, 200, nil)
	drain("recovered")
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 {
		t.Fatal("still open")
	}
	b.From = b.To
	b.To += 1000
	b.Events = []model.Event{e("new", 12*minute)}
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM alarms") != 1 {
		t.Fatal("old window reused")
	}
}

func TestQueueRestartAndPrivacy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.db")
	f := start(t, path)
	t0 := now() - minute
	token := watchForTest(t, f, t0)
	const secret = "confidential-value-987"
	url := "https://example.org/hook/" + secret
	f.call("PUT", "notifications/webhook", notify.Config{URL: url, Enabled: true}, "", 200, nil)
	var response object
	f.call("GET", "notifications", nil, "", 200, &response)
	encoded, _ := json.Marshal(response)
	if bytes.Contains(encoded, []byte(secret)) {
		t.Fatal("secret leaked")
	}
	if f.n("SELECT count(*) FROM notification_channels WHERE instr(config,'"+secret+"')>0") != 0 {
		t.Fatal("unsealed configuration")
	}
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 10, Window: 5}}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: t0, To: t0 + 1000, Events: []model.Event{{UID: "a", At: t0, Message: "FATAL " + secret}, {UID: "", At: t0}}}
	f.call("POST", "agent/batch", b, token, 400, nil)
	if f.n("SELECT count(*) FROM deliveries") != 0 {
		t.Fatal("outbox must roll back")
	}
	b.Events = b.Events[:1]
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("critical alarm delayed")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	d := &fixtureSender{err: errors.New("temporary")}
	f.s.sender = d
	ok, err := f.s.dispatch(t.Context(), "webhook")
	if !ok || err != nil || f.n("SELECT attempts FROM deliveries") != 1 {
		t.Fatal(err)
	}
	f.call("POST", "alarms/1/resolve", object{}, "", 200, nil)
	if ok, _ := f.s.dispatch(t.Context(), "webhook"); ok {
		t.Fatal("resolution overtook opening")
	}
	if _, err = f.s.db.Exec("UPDATE deliveries SET next_at=0 WHERE event='opened'"); err != nil {
		t.Fatal(err)
	}
	d.err = nil
	for i := 0; i < 2; i++ {
		if ok, err = f.s.dispatch(t.Context(), "webhook"); !ok || err != nil {
			t.Fatal(i, err)
		}
	}
	if d.events[0].ID != d.events[1].ID || d.events[2].Event != "resolved" || f.n("SELECT count(*) FROM deliveries WHERE state='sent'") != 2 {
		t.Fatal(d.events)
	}
	encoded, _ = json.Marshal(d.events)
	if bytes.Contains(encoded, []byte(secret)) {
		t.Fatal("raw content leaked")
	}
	info, err := os.Stat(path + ".notifications.key")
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("key permissions", err)
	}
}

func TestNotificationAccessAndConfiguration(t *testing.T) {
	f := start(t, ":memory:")
	f.call("GET", "notifications", nil, "", 401, nil)
	f.call("POST", "notifications/email/test", nil, "", 401, nil)
	f.call("PUT", "notifications/telegram", object{}, "", 401, nil)
	f.login()
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 0, Window: 5}}, "", 400, nil)
	f.call("PUT", "notifications/webhook", object{"url": "http://localhost"}, "", 400, nil)
	f.call("PUT", "notifications/telegram", notify.Config{Token: "123456:" + strings.Repeat("K", 28), Chat: "-1002345678"}, "", 200, nil)
	f.call("PUT", "notifications/telegram", notify.Config{Enabled: true, Chat: "-1002345678"}, "", 200, nil)
	f.call("POST", "notifications/telegram/test", object{}, "", 202, nil)
	f.call("POST", "notifications/telegram/test", object{}, "", 429, nil)
	f.call("DELETE", "notifications/telegram", nil, "", 200, nil)
	if f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 1 {
		t.Fatal("queued test not cancelled")
	}
	f.call("POST", "notifications/telegram/test", object{}, "", 404, nil)
	demo, err := Open(":memory:", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer demo.Close()
	for _, method := range []string{"GET", "PUT", "POST", "DELETE"} {
		r := httptest.NewRequest(method, "http://localhost/api/v1/notifications", nil)
		w := httptest.NewRecorder()
		demo.notifications(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code)
		}
	}
}

func TestDispatchLoopStops(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/notify"}, "", 200, nil)
	f.call("POST", "notifications/webhook/test", nil, "", 202, nil)
	f.s.sender = &fixtureSender{}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); f.s.RunNotifications(ctx) }()
	for f.n("SELECT count(*) FROM deliveries WHERE state='sent'") == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("no delivery")
		case <-time.After(time.Millisecond * 20):
		}
	}
	cancel()
	<-done
}

func TestUnavailableChannelKeyDoesNotStopLogIngest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	f := start(t, path)
	t0 := now() - 10000
	token := watchForTest(t, f, t0)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/hook"}, "", 200, nil)
	f.h.Close()
	f.s.Close()
	if err := os.Rename(path+".notifications.key", path+".safe"); err != nil {
		t.Fatal(err)
	}
	f = start(t, path)
	f.login()
	f.call("GET", "notifications", nil, "", 503, nil)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: t0, To: t0 + 20, Events: []model.Event{{UID: "new", At: t0, Message: "ERROR 1"}}}, token, 200, nil)
	if f.n("SELECT count(*) FROM logs") != 1 || f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 1 {
		t.Fatal("ingest or enqueue stopped")
	}
	f.h.Close()
	f.s.Close()
	if err := os.Rename(path+".safe", path+".notifications.key"); err != nil {
		t.Fatal(err)
	}
	f = start(t, path)
	f.login()
	f.call("GET", "notifications", nil, "", 200, nil)
}

func TestMutedSourceAndRetryLimit(t *testing.T) {
	f := start(t, ":memory:")
	startAt := now() - 30000
	token := watchForTest(t, f, startAt)
	for _, kind := range []string{"telegram", "webhook"} {
		f.call("PUT", "notifications/"+kind, notify.Config{Enabled: true, Chat: "12345", URL: "https://example.org/hook", Token: "123456:" + strings.Repeat("q", 32)}, "", 200, nil)
	}
	p := policy{Threshold: 1, Window: 5, Muted: true}
	f.call("PATCH", "sources/1", object{"policy": p}, "", 200, nil)
	batch := func(n int64, msg string) {
		ts := startAt + n
		f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: ts, To: ts + 1, Events: []model.Event{{UID: msg, At: ts, Message: msg}}}, token, 200, nil)
	}
	batch(0, "ERROR silent")
	if f.n("SELECT count(*) FROM alarms") != 1 || f.n("SELECT count(*) FROM deliveries") != 0 {
		t.Fatal("mute changed alarm behavior")
	}
	p.Muted = false
	f.call("PATCH", "sources/1", object{"policy": p}, "", 200, nil)
	batch(1, "ERROR new")
	f.call("POST", "alarms/2/resolve", object{}, "", 200, nil)
	d := &fixtureSender{err: errors.New("unavailable")}
	f.s.sender = d
	for i := 0; i < 4; i++ {
		if _, err := f.s.db.Exec("UPDATE deliveries SET next_at=0"); err != nil {
			t.Fatal(err)
		}
		if ok, err := f.s.dispatch(t.Context(), "webhook"); err != nil || !ok {
			t.Fatal(err)
		}
	}
	if f.n("SELECT count(*) FROM deliveries WHERE state='failed' AND attempts=4") != 1 || f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 1 {
		t.Fatal("failure limit or dependent resolution")
	}
	if f.n("SELECT count(*) FROM deliveries WHERE channel='telegram' AND state='pending'") != 2 {
		t.Fatal("unrelated destination affected")
	}
	p.Muted = true
	f.call("PATCH", "sources/1", object{"policy": p}, "", 200, nil)
	if f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 0 {
		t.Fatal("mute must cancel pending deliveries")
	}
}

type stalledTargetSender struct {
	entered chan struct{}
	healthy chan notify.Event
	release chan struct{}
}

func (s *stalledTargetSender) Send(ctx context.Context, _ string, c notify.Config, e notify.Event) error {
	if c.URL == "https://example.org/slow" {
		select {
		case s.entered <- struct{}{}:
		default:
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-s.release:
			return errors.New("mock timeout")
		}
	}
	select {
	case s.healthy <- e:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func TestStalledTargetDoesNotDelayAnotherWebhook(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/slow"}, "", 200, nil)
	var dest struct{ ID string }
	f.call("POST", "notifications/targets", object{"kind": "webhook", "name": "urgent", "config": notify.Config{Enabled: true, URL: "https://example.org/fast"}}, "", 200, &dest)
	f.call("PUT", "notifications/"+dest.ID+"/routing", routingPolicy{Version: 1, Mode: "filtered", Rules: []routingRule{{Scope: "agent", AgentID: 1, Types: []string{"critical"}}}}, "", 200, nil)
	batch := model.Batch{SourceID: 1, From: at, To: at + 10}
	for i := range 10 {
		label := string(rune('a' + i))
		batch.Events = append(batch.Events, model.Event{At: at + int64(i), UID: label, Message: "ERROR issue " + label})
	}
	f.call("POST", "agent/batch", batch, key, 200, nil)
	at += 10
	sink := &stalledTargetSender{make(chan struct{}, 2), make(chan notify.Event, 2), make(chan struct{})}
	f.s.sender = sink
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); f.s.RunNotifications(ctx) }()
	defer func() { cancel(); <-done }()
	select {
	case <-sink.entered:
	case <-ctx.Done():
		t.Fatal("slow destination never started")
	}
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 1, Events: []model.Event{{UID: "fatal", At: at, Message: "FATAL db"}}}, key, 200, nil)
	select {
	case e := <-sink.healthy:
		if e.Level != "critical" || len(sink.entered) != 0 {
			t.Fatal("unexpected alert or concurrent sends to one destination")
		}
	case <-ctx.Done():
		t.Fatal("healthy destination blocked")
	}
}
