package api

import (
	"encoding/json"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/deploy"
	"logscope/internal/model"
	"logscope/internal/notify"
	"logscope/internal/provision"
)

const maintenancePath = "agents/1/maintenance"

func maintenanceFixture(t *testing.T, demo bool) *fixture {
	t.Helper()
	s, err := Open(":memory:", pass, demo)
	if err != nil {
		t.Fatal(err)
	}
	s.publicURL = "https://center.example"
	h := httptest.NewTLSServer(s.Handler(nil))
	client := h.Client()
	client.Jar, _ = cookiejar.New(nil)
	t.Cleanup(func() { h.Close(); s.Close() })
	return &fixture{t, s, client, h}
}

func TestMaintenanceAccess(t *testing.T) {
	plain := start(t, ":memory:")
	plain.login()
	plain.call("POST", maintenancePath, object{}, "", 403, nil)
	maintenanceFixture(t, true).call("POST", maintenancePath, object{}, "", 403, nil)
	f := maintenanceFixture(t, false)
	f.call("GET", maintenancePath, nil, "", 401, nil)
	f.call("POST", maintenancePath, object{}, "", 401, nil)
	f.login()
	f.call("GET", maintenancePath, nil, "", 404, nil)
	key := f.register("192.0.2.1")
	f.call("POST", "agent/sync", model.Inventory{Host: "box", IP: "192.0.2.99"}, key, 200, nil)
	var data maintenanceTarget
	f.call("GET", maintenancePath, nil, "", 200, &data)
	if data.IP != "192.0.2.1" || data.Port != 22 || data.Build != "" || data.Synced == 0 {
		t.Fatal("legacy agent or target mismatch")
	}
	pin := "SHA256:" + strings.Repeat("A", 43)
	f.exec("UPDATE agent_state SET fingerprint=? WHERE agent_id=1", pin)
	input := object{"action": "remove", "username": "operator", "password": "test-only", "ip": "192.0.2.1", "fingerprint": pin}
	rejected := func(status int) { f.call("POST", maintenancePath, input, "", status, nil) }
	rejected(400)
	input["confirm"] = true
	rejected(400)
	input["confirmName"] = "192.0.2.1"
	input["ip"] = "192.0.2.99"
	rejected(409)
	input["ip"] = "192.0.2.1"
	input["fingerprint"] = "SHA256:" + strings.Repeat("B", 43)
	rejected(409)
	input["fingerprint"] = pin
	input["action"] = "retire"
	rejected(400)
	input["action"] = "shell"
	rejected(400)
	input["action"] = "update"
	input["docker"] = true
	rejected(400)
	delete(input, "docker")
	f.s.publicURL = ""
	rejected(403)
	f.s.publicURL = "https://center.example"
	if !f.s.reserveInstall(installation{ID: "setup", Stage: "inventory", started: time.Now()}) {
		t.Fatal("request left a lock behind")
	}
	rejected(409)
	if f.n("SELECT count(*) FROM agent_jobs") != 0 {
		t.Fatal("invalid request started maintenance")
	}
}

func TestMaintenanceInventory(t *testing.T) {
	f := start(t, ":memory:")
	key := watchForTest(t, f, now()-minute)
	job := installation{ID: "upgrade", AgentID: 1, started: time.Now()}
	build := strings.Repeat("a", 64)
	first, second := strings.Repeat("A", 26), strings.Repeat("B", 26)
	req := provision.Request{Target: provision.Target{IP: "192.0.2.3", Port: 2222}, Username: "private-user", Password: "private-pass", Fingerprint: "SHA256:" + strings.Repeat("K", 43)}
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('upgrade',1,'update','applying',?)", now())
	f.call("POST", "agents/1/rotate", object{}, "", 404, nil)
	if err := f.s.saveMaintenance(job, req, "update"); err != nil {
		t.Fatal(err)
	}
	record := func(value string, at int64) {
		tx, err := f.s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = recordBuild(tx, 1, value, at); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want bool) {
		t.Helper()
		ok, err := f.s.verifiedInventory(job, "amd64", build, first)
		if err != nil || ok != want {
			t.Fatalf("verified=%v, want %v, error %v", ok, want, err)
		}
	}
	check(false)
	value := "amd64:" + build + ":"
	record(value+second, job.started.UnixMilli()-1)
	f.call("POST", "agent/metrics", metricsFixture(), key, 200, nil)
	check(false)
	for _, v := range []string{"", "bad", value + first, "arm64:" + build + ":" + second, "amd64:" + strings.Repeat("b", 64) + ":" + second} {
		record(v, now())
		check(false)
	}
	f.exec("UPDATE sources SET present=0")
	record(value+second, now())
	check(false)
	f.exec("UPDATE sources SET present=1")
	check(true)
	var info object
	f.call("GET", maintenancePath, nil, "", 200, &info)
	raw, _ := json.Marshal(info)
	if info["ip"] != req.IP || info["port"] != float64(2222) || info["fingerprint"] != req.Fingerprint || info["build"] != build || f.n("SELECT tracked FROM sources") != 1 {
		t.Fatal("unexpected state after sync")
	}
	for _, secret := range []string{req.Username, req.Password, key, second, "tokenHash", "instance"} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("maintenance response exposed private fields")
		}
	}
}

func TestRetirementPreservesArchive(t *testing.T) {
	f := maintenanceFixture(t, false)
	at := now() - 4*minute
	key := watchForTest(t, f, at)
	f.register("pilot [#1]") // archive naming must not block removal on the host
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 10, Events: []model.Event{{UID: "1", At: at + 2, Message: "ERROR test"}}}, key, 200, nil)
	f.call("POST", "agent/metrics", metricsFixture(), key, 200, nil)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	req := object{"action": "retire", "confirm": true, "confirmName": "pilot"}
	f.call("POST", maintenancePath, req, "", 409, nil)
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", at)
	f.checkOffline(now())
	if f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 1 {
		t.Fatal("no offline delivery")
	}
	f.exec("INSERT INTO source_health(source_id,down_since) VALUES(1,?) ON CONFLICT DO UPDATE SET down_since=excluded.down_since", at)
	f.exec(`INSERT INTO alarms(source_id,category,fingerprint,severity,message,first_seen,last_seen)
 VALUES(1,'service_down',?,'critical','test',?,?)`, digest("service"), at, at)
	f.call("POST", maintenancePath, req, "", 200, nil)
	f.checkOffline(now() + 2*minute)
	for _, query := range []string{
		"SELECT count(*) FROM sources WHERE present=1 OR tracked=1",
		"SELECT count(*) FROM alarms WHERE category!='log' AND resolved IS NULL",
		"SELECT count(*) FROM deliveries WHERE state='pending'",
		"SELECT count(*) FROM source_health WHERE down_since!=0",
		"SELECT count(*) FROM pragma_foreign_key_check",
	} {
		if f.n(query) != 0 {
			t.Fatal(query)
		}
	}
	if f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 2 ||
		f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 1 ||
		f.n("SELECT count(*) FROM alarms WHERE category='log' AND resolved IS NULL") != 1 ||
		f.n("SELECT count(*) FROM logs") != 1 || f.n("SELECT count(*) FROM agent_metrics") != 1 ||
		int64(f.n("SELECT cursor FROM sources")) != at+10 {
		t.Fatal("history or cursor lost")
	}
	var data maintenanceTarget
	f.call("GET", maintenancePath, nil, "", 200, &data)
	if data.Removed == 0 || len(data.Jobs) != 1 || data.Jobs[0].Stage != "ready" || data.Jobs[0].Finished == 0 {
		t.Fatal(data.Jobs)
	}
	for _, path := range []string{"agent/sync", "agent/metrics", "agent/batch"} {
		f.call("POST", path, object{}, key, 401, nil)
	}
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 409, nil)
	f.call("POST", "agents/1/rotate", object{}, "", 404, nil)
	f.call("POST", maintenancePath, req, "", 409, nil)
	// Simulate an upload which was authorized before the retirement transaction.
	tx, err := f.s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "/api/v1/agent/sync", nil)
	r.Header.Set("Authorization", "Bearer "+key)
	res := httptest.NewRecorder()
	if validAgentTx(res, r, tx, 1) || res.Code != 401 {
		t.Fatal("stale agent request accepted")
	}
	tx.Rollback()
	if f.register("pilot") == key {
		t.Fatal("key reused")
	}
}

func TestInterruptedMaintenance(t *testing.T) {
	path := filepath.Join(t.TempDir(), "maintenance.db")
	f := start(t, path)
	f.login()
	token := f.register("box")
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('test',1,'remove','applying',?)", now())
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	var info maintenanceTarget
	f.call("GET", maintenancePath, nil, "", 200, &info)
	if len(info.Jobs) != 1 || info.Jobs[0].Stage != "interrupted" || info.Jobs[0].Finished == 0 || info.Removed != 0 {
		t.Fatal(info.Jobs)
	}
	f.call("POST", "agent/sync", model.Inventory{Host: "linux"}, token, 200, nil)
	f.call("POST", "agents/1/rotate", object{}, "", 200, nil)
}

func TestAgentReleasesRejectStaleSelection(t *testing.T) {
	f := maintenanceFixture(t, false)
	f.login()
	key := f.register("box")
	f.call("POST", "agent/sync", model.Inventory{Host: "box", IP: "192.0.2.99"}, key, 200, nil)
	pin := "SHA256:" + strings.Repeat("A", 43)
	f.exec("UPDATE agent_state SET ssh_ip='192.0.2.7',fingerprint=?,build=?,arch='amd64' WHERE agent_id=1", pin, strings.Repeat("a", 64))
	var data struct {
		Agents []struct{ IP, Build, Bundle, Fingerprint string }
	}
	f.call("GET", "agent-releases", nil, "", 200, &data)
	if len(data.Agents) != 1 || data.Agents[0].IP != "192.0.2.7" || data.Agents[0].Fingerprint != pin || data.Agents[0].Build != strings.Repeat("a", 64) || data.Agents[0].Bundle != deploy.Build("amd64") {
		t.Fatal(data)
	}
	f.call("POST", maintenancePath, object{"action": "update", "username": "operator", "password": "test-only", "ip": "192.0.2.7", "port": 22, "fingerprint": pin, "confirm": true, "expectedBuild": strings.Repeat("b", 64), "expectedBundle": data.Agents[0].Bundle}, "", 409, nil)
	if f.n("select count(*) from agent_jobs") != 0 {
		t.Fatal("stale selection started a rollout")
	}
}
