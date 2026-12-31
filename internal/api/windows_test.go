package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
	"logscope/internal/notify"
)

const windowsPath = "maintenance-windows"

func windowRequest(agent, source, starts int64) object {
	return object{"agentId": agent, "sourceId": source, "starts": starts, "durationMinutes": 60, "note": "  test-note  "}
}

func (f *fixture) plan(agent, source, starts int64) maintenanceWindow {
	f.t.Helper()
	var v maintenanceWindow
	f.call("POST", windowsPath, windowRequest(agent, source, starts), "", 200, &v)
	if v.ID == 0 || v.Starts == 0 || v.Ends-v.Starts != hour || starts != 0 && v.Starts != starts {
		f.t.Fatal("bad window", v)
	}
	return v
}

func (f *fixture) stop(id int64, status int) {
	f.t.Helper()
	f.call("DELETE", fmt.Sprintf("%s/%d", windowsPath, id), nil, "", status, nil)
}

func TestWindowScopeAndSchedule(t *testing.T) {
	f := start(t, ":memory:")
	f.call("GET", windowsPath, nil, "", 401, nil)
	f.call("POST", windowsPath, windowRequest(1, 0, 0), "", 401, nil)
	demo := maintenanceFixture(t, true)
	demo.call("GET", windowsPath, nil, "", 404, nil)
	demo.call("POST", windowsPath, windowRequest(1, 0, 0), "", 404, nil)
	watchForTest(t, f, now()-minute)
	f.register("private")
	f.exec("INSERT INTO sources(agent_id,kind,key,name,state,detail,tracked) VALUES(1,'docker','abc','face-engine','running','',1),(1,'service','ignored','ignored','running','',0)")
	f.edit("POST", "groups", object{"name": "Pilot", "agentIds": []int{1}}, 200)
	f.edit("POST", "users", userEdit("viewer", "viewer", 1), 200)
	f.edit("POST", "users", userEdit("operator", "operator", 1), 200)
	v := f.plan(1, 1, 0)
	for _, role := range []string{"viewer", "operator"} {
		u := f.signIn(role, personalPassword, 200)
		u.call("GET", windowsPath, nil, "", 403, nil)
		u.call("POST", windowsPath, windowRequest(1, 0, 0), "", 403, nil)
		u.stop(v.ID, 403)
		var rows []struct{ ID, PauseUntil int64 }
		u.call("GET", "agents/1/sources", nil, "", 200, &rows)
		if len(rows) != 3 {
			t.Fatal("bad source count")
		}
		for _, row := range rows {
			if (row.ID == 1) != (row.PauseUntil == v.Ends) {
				t.Fatal("leaked pause", row)
			}
		}
		var info json.RawMessage
		u.call("GET", "overview", nil, "", 200, &info)
		if strings.Contains(string(info), "test-note") || strings.Contains(string(info), "private") {
			t.Fatal("window info leaked")
		}
	}
	f.call("POST", windowsPath, windowRequest(2, 1, 0), "", 404, nil)
	f.call("POST", windowsPath, windowRequest(1, 3, 0), "", 404, nil)
	f.call("POST", windowsPath, windowRequest(9, 0, 0), "", 404, nil)
	for _, input := range []object{
		{"agentId": 1, "durationMinutes": 30, "starts": 0},
		{"agentId": 1, "sourceId": 0, "durationMinutes": 30},
		windowRequest(1, -1, 0), windowRequest(1, 0, now()-minute), windowRequest(1, 0, now()+366*day),
		{"agentId": 1, "sourceId": 0, "starts": 0, "durationMinutes": 0},
		{"agentId": 1, "sourceId": 0, "starts": 0, "durationMinutes": 10081},
		{"agentId": 1, "sourceId": 0, "starts": 0, "durationMinutes": 60, "note": strings.Repeat("ş", 121)},
	} {
		f.call("POST", windowsPath, input, "", 400, nil)
	}
	f.call("POST", windowsPath, windowRequest(1, 0, v.Ends-1), "", 409, nil)
	f.call("POST", windowsPath, windowRequest(1, 1, 0), "", 409, nil)
	f.plan(1, 2, 0)
	second := f.plan(2, 0, 0)
	future := f.plan(1, 0, second.Ends)
	f.call("POST", windowsPath, windowRequest(1, 2, future.Starts), "", 409, nil)
	f.stop(future.ID, 200)
	f.stop(future.ID, 409)
	f.stop(999, 404)
	var list struct{ Windows, History []maintenanceWindow }
	f.call("GET", windowsPath, nil, "", 200, &list)
	if len(list.Windows) != 3 || len(list.History) != 1 || list.History[0].StoppedBy != "admin" || list.History[0].Stopped >= future.Starts || list.Windows[0].Note != "test-note" {
		t.Fatal("bad cancellation", list)
	}
	audit := f.audit("category=notification&outcome=success")
	if len(audit) != 5 || audit[0].Action != "notification.window_stop" || audit[4].Action != "notification.window_create" || audit[4].Target != "pilot / application" {
		t.Fatal("bad audit", audit)
	}
	checkAuditPrivacy(t, audit, "test-note")
	f.exec("CREATE TRIGGER fail_change BEFORE INSERT ON audit_events WHEN NEW.outcome='success' BEGIN SELECT RAISE(ABORT, 'test'); END")
	f.stop(v.ID, 500)
	if f.n("SELECT stopped FROM maintenance_windows WHERE id=1") != 0 {
		t.Fatal("stop without audit")
	}
}

func TestWindowOutboxAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify.db")
	f := start(t, path)
	at := now() - minute
	token := watchForTest(t, f, at)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/hook"}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 1, Window: 5, Repeat: 1}}, "", 200, nil)
	batch := func(n int64, text string) {
		f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at + n, To: at + n + 1, Events: []model.Event{{UID: fmt.Sprint(n), At: at + n, Message: text}}}, token, 200, nil)
	}
	batch(0, "ERROR previous")
	f.deliver(1)
	f.exec("UPDATE deliveries SET created=created-120000")
	v := f.plan(1, 1, 0)
	batch(1, "ERROR previous")
	f.call("POST", "alarms/1/resolve", object{}, "", 200, nil)
	batch(2, "ERROR brief")
	// SQLite AUTOINCREMENT may reserve an ID for the previous upsert.
	brief := f.n("SELECT id FROM alarms WHERE message='ERROR brief'")
	f.call("POST", fmt.Sprintf("alarms/%d/resolve", brief), object{}, "", 200, nil)
	batch(3, "ERROR persistent")
	batch(4, "ERROR persistent")
	persistent := int64(f.n("SELECT id FROM alarms WHERE message='ERROR persistent'"))
	if f.n("SELECT count(*) FROM logs") != 5 || f.n("SELECT count(*) FROM alarms") != 3 || f.n("SELECT count(*) FROM deliveries WHERE event='reminder'") != 0 || f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 1 {
		t.Fatal("bad short incident or reminders")
	}
	var alarms struct {
		Rows []struct{ PauseUntil, Count int64 }
	}
	f.call("GET", "alarms?agent=1&source=1&state=open", nil, "", 200, &alarms)
	if len(alarms.Rows) != 1 || alarms.Rows[0].PauseUntil != v.Ends || alarms.Rows[0].Count != 2 {
		t.Fatal("missing paused alarm", alarms)
	}
	f.deliver(0)
	f.call("POST", "notifications/webhook/test", object{}, "", 202, nil)
	if f.deliver(1)[0].Event != "test" {
		t.Fatal("explicit test should bypass window")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	f.deliver(0)
	var deliveries struct {
		History []struct {
			State      string
			PauseUntil int64
		}
	}
	f.call("GET", "notifications", nil, "", 200, &deliveries)
	var waiting int
	for _, d := range deliveries.History {
		if d.State == "pending" && d.PauseUntil == v.Ends {
			waiting++
		}
	}
	if waiting != 2 {
		t.Fatal("lost paused deliveries after restart", deliveries)
	}
	f.stop(v.ID, 200)
	sent := f.deliver(2)
	if sent[0].Alarm != 1 || sent[0].Event != "resolved" || sent[1].Alarm != persistent || sent[1].Count != 2 || sent[1].Event != "opened" {
		t.Fatal("wrong messages after early stop", sent)
	}
	f.deliver(0)
}

func TestWindowAgentHealthAndRetries(t *testing.T) {
	f := start(t, ":memory:")
	token := watchForTest(t, f, now()-minute)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/hook"}, "", 200, nil)
	s := f.plan(1, 1, 0)
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", now()-2*minute)
	f.checkOffline(now())
	if f.deliver(1)[0].Category != "agent_offline" {
		t.Fatal("source window muted the whole machine")
	}
	f.stop(s.ID, 200)
	f.call("POST", "agent/sync", model.Inventory{Host: "linux"}, token, 200, nil)
	f.s.sender = &fixtureSender{err: errors.New("test")}
	if ok, err := f.s.dispatch(t.Context(), "webhook"); err != nil || !ok {
		t.Fatal(err)
	}
	f.exec("UPDATE deliveries SET next_at=0 WHERE state='pending'")
	v := f.plan(1, 0, now()+hour)
	// Move the persisted schedule across both boundaries without sleeping.
	f.exec("UPDATE maintenance_windows SET starts=?,ends=? WHERE id=?", now()-minute, now()+minute, v.ID)
	f.deliver(0)
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", now()-2*minute)
	f.checkOffline(now())
	f.deliver(0)
	var info struct{ Agents []struct{ PauseUntil int64 } }
	f.call("GET", "overview", nil, "", 200, &info)
	if info.Agents[0].PauseUntil == 0 || f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 {
		t.Fatal("agent pause should preserve health")
	}
	f.call("POST", "agent/sync", model.Inventory{Host: "linux"}, token, 200, nil)
	f.deliver(0)
	if f.n("SELECT count(*) FROM deliveries WHERE state='pending' AND attempts=1") != 1 {
		t.Fatal("retry consumed during maintenance")
	}
	f.exec("UPDATE maintenance_windows SET ends=? WHERE id=?", now(), v.ID)
	// Both empty inventories also represent a genuine, ongoing service outage.
	if sent := f.deliver(2); sent[0].Event != "recovered" || sent[0].Alarm != 1 || sent[1].Category != "service_down" || sent[1].Event != "opened" {
		t.Fatal("retry should resume after expiry", sent)
	}
	f.stop(v.ID, 409)
}

func TestWindowStartsWhileDispatcherWaits(t *testing.T) {
	f := start(t, ":memory:")
	watchForTest(t, f, now()-minute)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/hook"}, "", 200, nil)
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", now()-2*minute)
	f.checkOffline(now())
	v := f.plan(1, 0, now()+hour)
	f.s.sender = &fixtureSender{}

	// Hold the only connection until the dispatcher has queued behind us.
	tx, err := f.s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	waits := f.s.db.Stats().WaitCount
	done := make(chan error, 1)
	go func() {
		sent, err := f.s.dispatch(t.Context(), "webhook")
		if sent {
			err = errors.New("dispatched using the time before the database wait")
		}
		done <- err
	}()
	deadline := time.Now().Add(5 * time.Second)
	for f.s.db.Stats().WaitCount == waits {
		if time.Now().After(deadline) {
			t.Fatal("dispatcher did not wait for the database")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(2 * time.Millisecond)
	if _, err = tx.Exec("UPDATE maintenance_windows SET starts=? WHERE id=?", now(), v.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	f.stop(v.ID, 200)
	f.deliver(1)
}

func TestWindowRetirement(t *testing.T) {
	f := maintenanceFixture(t, false)
	f.login()
	f.register("old")
	f.plan(1, 0, 0)
	f.plan(1, 0, now()+2*hour)
	f.call("POST", maintenancePath, object{"action": "retire", "confirm": true, "confirmName": "old"}, "", 200, nil)
	if f.n("SELECT count(*) FROM maintenance_windows WHERE stopped=0") != 0 {
		t.Fatal("retired agent kept plans")
	}
	f.call("POST", windowsPath, windowRequest(1, 0, 0), "", 404, nil)
}

func TestWindowFollowsDockerReplacementAndMute(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("node")
	first := dockerItem("first", "face-engine", "app")
	f.snapshot(key, first)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/hook"}, "", 200, nil)
	future := f.plan(1, 1, now()+hour)
	f.snapshot(key)
	f.snapshot(key)
	if sent := f.deliver(1); sent[0].Category != "container_down" {
		t.Fatal("future plan suppressed an early delivery")
	}
	f.exec("UPDATE maintenance_windows SET starts=?, ends=? WHERE id=?", now()-minute, now()+minute, future.ID)
	watches := f.snapshot(key, dockerItem("second", "face-engine-2", "app"))
	if len(watches) != 1 || watches[0].ID != 1 || watches[0].Key != "second" {
		t.Fatal("window broke replacement", watches)
	}
	var list struct{ Windows []maintenanceWindow }
	f.call("GET", windowsPath, nil, "", 200, &list)
	if len(list.Windows) != 1 || list.Windows[0].Source != "face-engine-2" {
		t.Fatal("window lost source", list)
	}
	f.deliver(0)
	if f.n("SELECT count(*) FROM deliveries WHERE event='recovered' AND state='pending'") != 1 {
		t.Fatal("recovery lost during window")
	}
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 1, Window: 5, Muted: true}}, "", 200, nil)
	f.stop(future.ID, 200)
	f.deliver(0)
	if f.n("SELECT muted FROM source_policies WHERE source_id=1") != 1 {
		t.Fatal("ending window changed permanent mute")
	}
}
