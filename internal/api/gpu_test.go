package api

import (
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func TestGPUIncidentAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gpu.db")
	f := start(t, path)
	f.login()
	key := f.register("gpu-test")
	other := f.register("another")
	f.snapshot(key)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	metrics := func(m any) { f.call("POST", "agent/metrics", m, key, 200, nil) }
	good := metricsFixture()
	good.GPUDriver = &model.GPUDriver{Running: "595.120.01", Library: "595.120.01", Reader: "nvml"}
	metrics(good)
	// Neither insufficient evidence nor an unrelated reader error implies a mismatch.
	metrics(object{"cpuPercent": 0, "gpuStatus": "unavailable", "gpuReason": "permission_denied", "gpuDriver": object{"running": "595.120.01"}})
	if f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("spurious alarm")
	}
	// Working measurements with a temporary per-process NVML override.
	drift := metricsFixture()
	drift.GPUDriver = &model.GPUDriver{Running: "580.178.04", Library: "580.196.07", Reader: "nvml"}
	metrics(drift)
	metrics(drift)
	var overview struct {
		HealthOpen int
		Agents     []struct{ Metrics *metricSample }
	}
	f.call("GET", "overview", nil, "", 200, &overview)
	m := overview.Agents[1].Metrics
	if overview.HealthOpen != 1 || m == nil || !m.GPUMaintenance || m.GPUStatus != "ok" || *m.GPUDriver != *drift.GPUDriver {
		t.Fatalf("did not expose measurements and maintenance together: %+v", overview)
	}
	var page struct {
		Rows []struct {
			AgentID, SourceID             int
			Category, Message, Resolution string
		}
	}
	f.call("GET", "alarms?category=gpu_driver&agent=1", nil, "", 200, &page)
	if len(page.Rows) != 1 || page.Rows[0].SourceID != 0 || page.Rows[0].AgentID != 1 || !strings.Contains(page.Rows[0].Message, "580.196.07") {
		t.Fatal(page)
	}
	f.call("POST", "alarms/1/resolve", nil, "", 409, nil)
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	metrics(drift)
	f.call("POST", "agent/metrics", good, other, 200, nil)
	f.snapshot(key)
	metrics(object{"cpuPercent": 1, "gpuStatus": "unavailable", "gpuReason": "timeout"})
	metrics(object{"cpuPercent": 1, "gpuStatus": "unsupported", "gpuReason": "smi_missing"})
	if f.n("SELECT count(*) FROM alarms WHERE category='gpu_driver' AND resolved IS NULL") != 1 || f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("duplicate opening or false recovery after sync, restart or missing sample")
	}
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", now()-2*minute)
	f.checkOffline(now())
	if f.n("SELECT count(*) FROM alarms WHERE agent_id=1 AND resolved IS NULL") != 2 {
		t.Fatal("driver alarm suppressed offline detection")
	}
	metrics(good)
	metrics(good)
	if f.n("SELECT count(*) FROM alarms WHERE category='agent_offline' AND resolved IS NULL") != 1 {
		t.Fatal("GPU recovery masked an offline agent")
	}
	f.call("GET", "alarms?category=gpu_driver&state=closed", nil, "", 200, &page)
	if len(page.Rows) != 1 || page.Rows[0].Resolution != "recovered" {
		t.Fatal(page)
	}
	f.snapshot(key)
	events := f.deliver(4)
	if events[0].Category != "gpu_driver" || events[0].Source != "" || events[0].Link != "https://logs.example.org/#alarms?agent=1&category=gpu_driver&state=all" ||
		events[0].Event != "opened" || events[2].Event != "recovered" || events[2].Alarm != events[0].Alarm || events[1].Category != "agent_offline" || events[3].Category != "agent_offline" {
		t.Fatal(events)
	}
}

func TestGPUMonitoringStopped(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("gpu-test")
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	access := func(action string) {
		tx, err := f.s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err = setJobAccess(tx, 1, action); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	// 12.1 agents can report the exact NVML diagnosis without version fields.
	fault := func() {
		f.call("POST", "agent/metrics", object{"cpuPercent": 1, "gpuStatus": "unavailable", "gpuReason": "version_mismatch"}, key, 200, nil)
	}
	fault()
	access("nvidia_off")
	fault()
	if f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 1 || f.n("SELECT count(*) FROM alarms") != 1 ||
		f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 1 || f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("disabled monitoring sent a recovery or reopened")
	}
	access("nvidia_on")
	fault()
	f.call("POST", "agent/metrics", metricsFixture(), key, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolution='recovered'") != 1 {
		t.Fatal("legacy recovery failed")
	}
	m := metricsFixture()
	m.GPUDriver = &model.GPUDriver{Running: "601.01", Installed: "602.00", Reader: "nvidia-smi"}
	f.call("POST", "agent/metrics", m, key, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 {
		t.Fatal("missed a pending module update")
	}
	tx, err := f.s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = retireAgent(tx, 1); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	f.call("POST", "agent/metrics", m, key, 401, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 || f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 2 {
		t.Fatal("retirement left an open GPU alarm")
	}
}

func TestGPUDriverValidation(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("test")
	for _, d := range []object{{"reader": "command"}, {"library": "GPU token=unsafe"}, {"installed": "580.1\n"}, {"running": "malformed"}, {"running": "580..01"}, {"running": "99999999.01"}, {"secret": "unsafe"}} {
		f.call("POST", "agent/metrics", object{"cpuPercent": 1, "gpuStatus": "unavailable", "gpuDriver": d}, key, 400, nil)
	}
	f.call("POST", "agent/metrics", object{"cpuPercent": 1, "gpuStatus": "unavailable", "gpuMaintenance": true}, key, 400, nil)
	if f.n("SELECT count(*) FROM agent_metrics") != 0 || f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("unvalidated GPU evidence stored")
	}
}

func TestGPUAlarmMigration(t *testing.T) {
	f := start(t, ":memory:")
	key := watchForTest(t, f, now()-minute)
	f.exec(`DROP TABLE alarms;
 CREATE TABLE alarms(id INTEGER PRIMARY KEY, source_id INTEGER REFERENCES sources(id), agent_id INTEGER REFERENCES agents(id),
 category TEXT NOT NULL CHECK(category IN ('log','agent_offline','service_down','container_down')),
 fingerprint BLOB NOT NULL, severity TEXT NOT NULL, message TEXT NOT NULL,
 first_seen INTEGER NOT NULL, last_seen INTEGER NOT NULL, occurrences INTEGER NOT NULL DEFAULT 1,
 resolved INTEGER, resolution TEXT NOT NULL DEFAULT '');
 CREATE UNIQUE INDEX open_offline ON alarms(agent_id) WHERE resolved IS NULL AND agent_id IS NOT NULL;
 INSERT INTO alarms VALUES(5,1,NULL,'log',x'01','error','msg',1,2,7,3,'resolved'),
 (7,NULL,1,'agent_offline',x'02','critical','offline',100,100,1,NULL,'');
 INSERT INTO deliveries(channel,revision,alarm_id,event,occurrences,created,next_at) VALUES('webhook',1,7,'opened',1,100,100)`)
	for range 2 {
		if err := initializeSchema(f.s.db); err != nil {
			t.Fatal(err)
		}
	}
	f.call("POST", "agent/metrics", object{"cpuPercent": 0, "gpuStatus": "unavailable", "gpuReason": "version_mismatch"}, key, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL AND agent_id=1") != 2 ||
		f.n("SELECT occurrences FROM alarms WHERE id=5 AND resolution='resolved'") != 7 ||
		f.n("SELECT count(*) FROM deliveries JOIN alarms ON alarms.id=deliveries.alarm_id WHERE alarms.id=7 AND category='agent_offline'") != 1 ||
		f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 || f.n("PRAGMA foreign_keys") != 1 {
		t.Fatal("schema migration lost alarm or delivery data")
	}
}
