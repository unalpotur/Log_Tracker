package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
)

func TestSSHKeyPromotion(t *testing.T) {
	f := start(t, ":memory:")
	old := watchForTest(t, f, now()-minute)
	job := installation{ID: "rotate", AgentID: 1, started: time.Now()}
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('rotate',1,'rotate','applying',?)", now())
	key := secret()
	if err := f.s.prepareKey(job, digest(key)); err != nil {
		t.Fatal(err)
	}
	inv := model.Inventory{Host: "linux", Sources: []model.Source{{Kind: "service", Key: "app.service", Name: "application"}}}
	f.call("POST", "agent/sync", inv, key, 401, nil)
	f.call("POST", "agent/sync", inv, old, 200, nil)
	f.exec("UPDATE agent_jobs SET stage='inventory'")
	f.call("POST", "agent/metrics", metricsFixture(), key, 401, nil)
	f.call("POST", "agent/batch", object{}, key, 401, nil)
	f.call("POST", "agent/sync", model.Inventory{Host: "missing"}, key, 401, nil)
	f.call("POST", "agent/sync", model.Inventory{Host: ""}, key, 400, nil)
	f.call("POST", "agent/sync", inv, old, 200, nil)
	if ok, err := f.s.verifiedAccess(1, "rotate", 0, digest(key)); ok || err != nil {
		t.Fatal("old token confirmed replacement")
	}
	f.exec(`CREATE TRIGGER abort_sync BEFORE UPDATE OF last_seen ON agents BEGIN SELECT RAISE(ABORT,'test sync failure'); END`)
	f.call("POST", "agent/sync", inv, key, 500, nil)
	f.exec("DROP TRIGGER abort_sync")
	f.call("POST", "agent/sync", inv, old, 200, nil)
	var watches []model.Watch
	f.call("POST", "agent/sync", inv, key, 200, &watches)
	if len(watches) != 1 || watches[0].ID != 1 || f.n("SELECT count(*) FROM agent_key_changes") != 0 {
		t.Fatal("rotation changed watches or left an extra key")
	}
	if ok, err := f.s.verifiedAccess(1, "rotate", 0, digest(key)); !ok || err != nil {
		t.Fatal("rotation unconfirmed")
	}
	f.call("POST", "agent/sync", inv, old, 401, nil)
	f.call("POST", "agent/metrics", metricsFixture(), key, 200, nil)
	var result json.RawMessage
	f.call("GET", maintenancePath, nil, "", 200, &result)
	if bytes.Contains(result, []byte(key)) || bytes.Contains(result, []byte(old)) || bytes.Contains(result, []byte("token_hash")) {
		t.Fatal("secret in response")
	}
}

func TestRotationInterruptedExpiredOrSuperseded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pending.db")
	f := start(t, path)
	old := watchForTest(t, f, now()-minute)
	newKey := secret()
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('a',1,'rotate','applying',?)", now())
	if err := f.s.prepareKey(installation{ID: "a", AgentID: 1}, digest(newKey)); err != nil {
		t.Fatal(err)
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	inv := model.Inventory{Host: "linux", Sources: []model.Source{{Kind: "service", Key: "app.service", Name: "app"}}}
	f.call("POST", "agent/sync", inv, newKey, 200, nil)
	f.call("POST", "agent/sync", inv, old, 401, nil)
	for _, stage := range []string{"failed", "pending", "interrupted"} {
		replacement := secret()
		f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started,finished) VALUES(?,1,'rotate',?,?,?)", stage, stage, now(), now())
		if err := f.s.prepareKey(installation{ID: stage, AgentID: 1}, digest(replacement)); err != nil {
			t.Fatal(err)
		}
		if stage == "pending" {
			f.exec("UPDATE agent_key_changes SET expires=1")
		}
		if stage == "interrupted" {
			f.call("POST", "agents/1/rotate", object{}, "", 200, nil)
			if f.n("SELECT count(*) FROM agent_key_changes") != 0 {
				t.Fatal("manual rotation must revoke staged keys")
			}
		}
		f.call("POST", "agent/sync", inv, replacement, 401, nil)
	}
}

func TestDockerPauseAndResume(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("box")
	src := dockerItem("docker-id", "app", "project")
	f.snapshot(key, src)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	cursor := f.n("SELECT cursor FROM sources")
	f.exec("INSERT INTO source_health(source_id,down_since) VALUES(1,1) ON CONFLICT DO UPDATE SET down_since=1")
	f.exec(`INSERT INTO alarms(source_id,category,fingerprint,severity,message,first_seen,last_seen) VALUES(1,'container_down',?,'critical','test',1,1)`, digest("down"))
	sync := func(header string, sources ...model.Source) {
		b, _ := json.Marshal(model.Inventory{Host: "box", Sources: sources})
		r, _ := http.NewRequest("POST", f.h.URL+"/api/v1/agent/sync", bytes.NewReader(b))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Logscope-Access", header)
		resp, err := f.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("sync failed %d", resp.StatusCode)
		}
	}
	sync("false,true")
	sync("false,true")
	if f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 1 || f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 || f.n("SELECT down_since FROM source_health") != 0 {
		t.Fatal("intentional pause generated a health alert")
	}
	var ov struct {
		Agents []struct {
			Issues        int
			DockerEnabled *bool
		}
	}
	f.call("GET", "overview", nil, "", 200, &ov)
	if a := ov.Agents[0]; a.Issues != 0 || a.DockerEnabled == nil || *a.DockerEnabled {
		t.Fatal("paused Docker incorrectly reported as outage")
	}
	sync("true,true", src)
	sync("junk", src)
	var info maintenanceTarget
	f.call("GET", maintenancePath, nil, "", 200, &info)
	if info.Docker == nil || !*info.Docker || info.Nvidia == nil || !*info.Nvidia {
		t.Fatal("incorrect access state")
	}
	if f.n("SELECT cursor FROM sources WHERE present AND tracked") != cursor {
		t.Fatal("lost cursor")
	}
}

func TestAccessSettingsGuardsAndMigration(t *testing.T) {
	f := maintenanceFixture(t, false)
	f.login()
	f.register("192.0.2.1")
	for _, action := range []string{"rotate", "docker_on", "docker_off", "nvidia_on", "nvidia_off"} {
		input := object{"action": action, "ip": "192.0.2.2", "username": "operator", "password": "test-only", "fingerprint": "SHA256:" + strings.Repeat("A", 43)}
		f.call("POST", maintenancePath, input, "", 400, nil)
		input["confirm"] = true
		if action == "rotate" || action == "docker_on" {
			f.call("POST", maintenancePath, input, "", 400, nil)
		}
		input["confirmName"] = "192.0.2.1"
		f.call("POST", maintenancePath, input, "", 409, nil)
	}
	f.exec(`DROP TABLE agent_key_changes; DROP TABLE agent_jobs;
 CREATE TABLE agent_jobs(id TEXT PRIMARY KEY,agent_id INTEGER REFERENCES agents(id),action TEXT CHECK(action IN ('update','repair','remove','retire')),stage TEXT,started INTEGER,finished INTEGER,error TEXT);
 INSERT INTO agent_jobs VALUES('existing',1,'update','ready',10,11,'')`)
	if err := initializeSchema(f.s.db); err != nil {
		t.Fatal(err)
	}
	f.exec("INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES('extra',1,'nvidia_on','connecting',20)")
	if f.n("SELECT count(*) FROM agent_jobs") != 2 || f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 {
		t.Fatal("migration lost history")
	}
}

func TestGPUReasonInput(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("agent")
	for _, reason := range []string{"version_mismatch", "device_hidden", "permission_denied", "no_device", "driver_unavailable", "timeout", "invalid_output", "query_failed"} {
		f.call("POST", "agent/metrics", object{"cpuPercent": 0, "gpuStatus": "unavailable", "gpuReason": reason}, key, 200, nil)
	}
	f.call("POST", "agent/metrics", object{"cpuPercent": 0, "gpuStatus": "unsupported", "gpuReason": "smi_missing"}, key, 200, nil)
	f.call("POST", "agent/metrics", object{"cpuPercent": 0, "gpuStatus": "unsupported", "gpuReason": "timeout"}, key, 400, nil)
	f.call("POST", "agent/metrics", object{"cpuPercent": 0, "gpuStatus": "unavailable", "gpuReason": "driver detail must never be persisted"}, key, 400, nil)
	good := metricsFixture()
	good.GPUReason = "version_mismatch"
	f.call("POST", "agent/metrics", good, key, 400, nil)
}
