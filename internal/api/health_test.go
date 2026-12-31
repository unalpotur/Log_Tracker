package api

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func (f *fixture) exec(query string, args ...any) {
	f.t.Helper()
	if _, err := f.s.db.Exec(query, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) checkOffline(at int64) {
	f.t.Helper()
	if err := f.s.checkOffline(f.t.Context(), at); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) deliver(n int) []notify.Event {
	f.t.Helper()
	sent := &fixtureSender{}
	f.s.sender = sent
	f.s.publicURL = "https://logs.example.org"
	for i := range n + 1 {
		ok, err := f.s.dispatch(f.t.Context(), "webhook")
		if err != nil || ok != (i < n) {
			f.t.Fatalf("dispatch #%d: %v %v", i, ok, err)
		}
	}
	return sent.events
}

func TestAgentHealth(t *testing.T) {
	file := filepath.Join(t.TempDir(), "health.db")
	f := start(t, file)
	f.login()
	token := f.register("api")
	f.register("pending")
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	inv := model.Inventory{Host: "linux"}
	f.call("POST", "agent/sync", inv, token, 200, nil)
	at := now() - minute
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", at)
	f.checkOffline(at + minute - 1)
	if f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("early detection")
	}
	f.checkOffline(at + minute)
	f.checkOffline(at + 2*minute)
	var overview struct {
		Open, HealthOpen int
		Agents           []struct{ Alarms, HealthOpen int }
	}
	f.call("GET", "overview", nil, "", 200, &overview)
	if overview.Open != 1 || overview.HealthOpen != 1 || overview.Agents[0].HealthOpen != 1 || overview.Agents[1].Alarms != 0 {
		t.Fatalf("offline or pending count: %+v", overview)
	}
	var result struct {
		Rows []struct {
			Category, Kind, Agent, Source, Resolution string
			SourceID, Count                           int
			First, Resolved                           int64
		}
	}
	f.call("GET", "alarms?category=health&agent=1", nil, "", 200, &result)
	if len(result.Rows) != 1 {
		t.Fatal(result)
	}
	row := result.Rows[0]
	if row.Category != "agent_offline" || row.Kind != "agent" || row.SourceID != 0 || row.Source != "" || row.Agent != "api" || row.Count != 1 || row.First != at+minute {
		t.Fatal(row)
	}
	f.call("GET", "alarms?category=invalid", nil, "", 400, nil)
	f.call("POST", "alarms/1/resolve", nil, "", 409, nil)
	f.call("POST", "agent/sync", inv, "wrong", 401, nil)
	f.call("POST", "agent/sync", model.Inventory{}, token, 400, nil)
	f.h.Close()
	f.s.Close()
	f = start(t, file)
	f.login()
	f.checkOffline(at + 3*minute)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 || f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("opening lost or repeated")
	}
	var rotated struct{ Token string }
	f.call("POST", "agents/1/rotate", nil, "", 200, &rotated)
	f.call("POST", "agent/sync", inv, token, 401, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 {
		t.Fatal("secret rotation should not recover an agent")
	}
	for range 2 {
		f.call("POST", "agent/sync", inv, rotated.Token, 200, nil)
	}
	f.call("GET", "alarms?id=1&category=agent_offline&state=closed", nil, "", 200, &result)
	if len(result.Rows) != 1 || result.Rows[0].Resolution != "recovered" || result.Rows[0].Resolved == 0 {
		t.Fatal(result)
	}
	events := f.deliver(2)
	if events[0].Event != "opened" || events[1].Event != "recovered" || events[0].Agent != "api" || events[0].Source != "" ||
		events[0].Category != "agent_offline" || events[0].Link != "https://logs.example.org/#alarms?agent=1&category=agent_offline&state=all" {
		t.Fatal(events)
	}
	var history struct {
		History []struct{ Category, Agent string }
	}
	f.call("GET", "notifications", nil, "", 200, &history)
	if len(history.History) != 2 || history.History[0].Category != "agent_offline" || history.History[0].Agent != "api" {
		t.Fatal(history)
	}
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", at)
	f.checkOffline(at + minute)
	if f.n("SELECT count(*) FROM alarms") != 2 || f.n("SELECT count(*) FROM sources") != 0 || f.n("SELECT count(*) FROM logs") != 0 {
		t.Fatal("a new outage must not require a source or create a log")
	}
}

func TestSourceHealth(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	token := f.register("node")
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	inv := model.Inventory{Host: "linux", Sources: []model.Source{
		{Kind: "service", Key: "db.service", Name: "db.service", State: "running"},
		{Kind: "docker", Key: "abc", Name: "web", State: "running"},
		{Kind: "service", Key: "disabled.service", Name: "disabled.service", State: "failed"},
	}}
	sync := func() { f.call("POST", "agent/sync", inv, token, 200, nil) }
	sync()
	for _, id := range []int{1, 2} {
		f.call("PATCH", fmt.Sprintf("sources/%d", id), object{"tracked": true}, "", 200, nil)
	}
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 8, Window: 5, Quiet: 1, Repeat: 1}}, "", 200, nil)
	inv.Sources[0].State, inv.Sources[1].State = "failed", "restarting"
	sync()
	inv.Sources[0].State, inv.Sources[1].State = "running", "running"
	sync()
	inv.Sources[0].State, inv.Sources[1].State = "dead", "exited"
	sync()
	if f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("short interruption or untracked failure opened an alarm")
	}
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms") != 2 || f.n("SELECT count(*) FROM deliveries") != 2 {
		t.Fatal("expected one delivery per outage")
	}
	var result struct {
		Rows []struct {
			Category string
			SourceID int
		}
	}
	for _, tc := range []struct {
		path, category string
		id             int
	}{
		{"source=1&agent=1", "service_down", 1}, {"category=container_down", "container_down", 2},
	} {
		f.call("GET", "alarms?"+tc.path, nil, "", 200, &result)
		if len(result.Rows) != 1 || result.Rows[0].SourceID != tc.id || result.Rows[0].Category != tc.category {
			t.Fatal(result)
		}
	}
	f.call("POST", "alarms/1/resolve", nil, "", 409, nil)
	f.exec("UPDATE alarms SET last_seen=last_seen-120000")
	f.exec("UPDATE sources SET cursor=cursor-180000,since=since-180000 WHERE id=1")
	var watch []model.Watch
	f.call("POST", "agent/sync", inv, token, 200, &watch)
	f.exec("UPDATE agents SET last_seen=?", now()-minute)
	f.checkOffline(now())
	b := model.Batch{SourceID: 1, From: watch[0].From, To: now()}
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL AND category!='agent_offline'") != 2 ||
		f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL AND category='agent_offline'") != 0 {
		t.Fatal("valid empty batch should recover only agent connectivity")
	}
	inv.Sources[0].State, inv.Sources[1].State = "start", "unknown"
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 2 {
		t.Fatal("unknown states must not imply recovery")
	}
	inv.Sources[0].State, inv.Sources[1].State = "running", "running"
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 || f.n("SELECT count(*) FROM logs") != 0 {
		t.Fatal("unexpected health state or synthetic log")
	}
	events := f.deliver(6)
	for _, category := range []string{"service_down", "container_down", "agent_offline"} {
		var steps []string
		for _, e := range events {
			if e.Category == category {
				steps = append(steps, e.Event)
				if e.Agent != "node" || !strings.Contains(e.Link, "category="+category) {
					t.Fatal(e)
				}
			}
		}
		if strings.Join(steps, ",") != "opened,recovered" {
			t.Fatal(category, steps)
		}
	}
}

func TestMissingMutedAndStoppedChecks(t *testing.T) {
	f := start(t, ":memory:")
	token := watchForTest(t, f, now()-minute)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	inv := model.Inventory{Host: "linux", Issue: "systemctl: timeout"}
	sync := func() { f.call("POST", "agent/sync", inv, token, 200, nil) }
	sync()
	sync()
	inv.Sources = []model.Source{{Kind: "service", Key: "app.service", Name: "app.service", State: "inactive"}}
	sync()
	sync()
	inv.Issue = ""
	inv.Sources[0].State = "exited"
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("invalid discovery or oneshot triggered an outage")
	}
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 1, Window: 5, Muted: true}}, "", 200, nil)
	src := inv.Sources[0]
	inv.Sources = nil
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL AND message LIKE '%envanterde%'") != 1 {
		t.Fatal("missing unit not reported")
	}
	inv.Sources = []model.Source{src}
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 || f.n("SELECT count(*) FROM deliveries") != 0 {
		t.Fatal("muted source sent a message or failed to recover")
	}
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 1, Window: 5}}, "", 200, nil)
	inv.Sources[0].State = "failed"
	sync()
	sync()
	f.call("PATCH", "sources/1", object{"healthEnabled": false}, "", 200, nil)
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 1 || f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 1 {
		t.Fatal("disable did not end monitoring")
	}
	f.call("PATCH", "sources/1", object{"healthEnabled": true, "tracked": true}, "", 400, nil)
	f.call("PATCH", "sources/1", object{"healthEnabled": true}, "", 200, nil)
	sync()
	sync()
	f.call("PATCH", "sources/1", object{"tracked": false}, "", 200, nil)
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms") != 3 || f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 || f.n("SELECT count(*) FROM deliveries WHERE event='recovered'") != 0 {
		t.Fatal("untracking should cancel the check, not announce recovery")
	}
}

func TestHealthLoopShutdown(t *testing.T) {
	f := start(t, ":memory:")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); f.s.RunHealth(ctx) }()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("shutdown stalled")
	}
}

func TestHealthMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "upgrade.db")
	f := start(t, path)
	token := watchForTest(t, f, now()-minute)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	f.exec("DROP TABLE alarms")
	f.exec(`CREATE TABLE alarms (
 id INTEGER PRIMARY KEY, source_id INTEGER NOT NULL REFERENCES sources(id), fingerprint BLOB NOT NULL,
 severity TEXT NOT NULL, message TEXT NOT NULL, first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL,
 occurrences INTEGER NOT NULL DEFAULT 1, resolved INTEGER);
 CREATE UNIQUE INDEX open_alarms ON alarms(source_id,fingerprint) WHERE resolved IS NULL;
 INSERT INTO alarms VALUES(37,1,x'12','error','older',10,20,3,30),(41,1,x'34','critical','open',50,70,1,NULL);
 INSERT INTO deliveries(channel,revision,alarm_id,event,occurrences,created,next_at) VALUES('webhook',1,41,'opened',1,80,80)`)
	f.h.Close()
	f.s.Close()
	for range 2 {
		f = start(t, path)
		f.login()
		if f.n("PRAGMA foreign_keys") != 1 || f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 ||
			f.n("SELECT count(*) FROM alarms WHERE category='log'") != 2 || f.n("SELECT occurrences FROM alarms WHERE id=37 AND resolved=30") != 3 ||
			f.n("SELECT count(*) FROM deliveries JOIN alarms ON alarms.id=deliveries.alarm_id WHERE alarms.id=41 AND deliveries.state='pending'") != 1 {
			t.Fatal("existing alarm IDs, history, or delivery references changed")
		}
		f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: []model.Source{{Kind: "service", Key: "app.service", Name: "app.service", State: "running"}}}, token, 200, nil)
		if f.n("SELECT count(*) FROM sources WHERE tracked=1") != 1 {
			t.Fatal("lost watch")
		}
		f.h.Close()
		f.s.Close()
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if _, err = raw.Exec("PRAGMA foreign_keys=ON; DELETE FROM alarms WHERE id=41"); err == nil {
		t.Fatal("outbox lost its foreign key")
	}
}

func TestHealthUncertainDiscovery(t *testing.T) {
	f := start(t, ":memory:")
	token := watchForTest(t, f, now()-minute)
	unit := model.Source{Kind: "service", Key: "app.service", Name: "service", State: "inactive"}
	container := model.Source{Kind: "docker", Key: "old", Name: "worker", State: "running"}
	inv := model.Inventory{Host: "linux", Sources: []model.Source{unit, container}}
	sync := func() { f.call("POST", "agent/sync", inv, token, 200, nil) }
	sync()
	f.call("PATCH", "sources/2", object{"tracked": true, "followReplacements": false}, "", 200, nil)
	inv.Sources = inv.Sources[:1]
	inv.Issue = model.DockerInventoryIssue + " timeout"
	sync()
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE category='service_down'") != 1 || f.n("SELECT count(*) FROM alarms WHERE category='container_down'") != 0 {
		t.Fatal("a Docker discovery failure cannot stop service monitoring or prove an outage")
	}
	inv.Issue = ""
	sync()
	f.exec("UPDATE source_health SET down_since=? WHERE source_id=2", now()-2*minute)
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE category='container_down'") != 0 {
		t.Fatal("observations across a long gap must not confirm each other")
	}
	sync()
	container.Key = "new"
	inv.Sources = append(inv.Sources, container)
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE source_id=2 AND resolved IS NULL") != 1 || f.n("SELECT count(*) FROM sources WHERE key='new' AND tracked=1") != 0 {
		t.Fatal("a new container with the same name must not replace the old watch")
	}
	inv.Sources[1].Key = "old"
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE source_id=2 AND resolution='recovered'") != 1 {
		t.Fatal("original container failed to recover")
	}
}
