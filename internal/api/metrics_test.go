package api

import (
	"path/filepath"
	"testing"

	"logscope/internal/model"
)

func metricsFixture() model.Metrics {
	util, temp, cpu := float64(0), float64(46), float64(23.5)
	return model.Metrics{
		CPU: &cpu, Memory: &model.Memory{Used: 9 << 30, Total: 16 << 30},
		Disks:     []model.Disk{{Mount: "/", Memory: model.Memory{Used: 90, Total: 100}, Available: 5}},
		GPUs:      []model.GPU{{Name: "GPU A", Index: 0, Percent: &util, Temperature: &temp, Memory: &model.Memory{Used: 2 << 30, Total: 8 << 30}}},
		GPUStatus: "ok",
	}
}

func TestMetricsAccessAndPersistence(t *testing.T) {
	db := filepath.Join(t.TempDir(), "metrics.db")
	f := start(t, db)
	sample := metricsFixture()
	f.call("GET", "agents/1/metrics", nil, "", 401, nil)
	f.call("POST", "agent/metrics", sample, "bogus", 401, nil)
	f.login()
	token := f.register("local")
	other := f.register("remote")
	f.call("POST", "agent/metrics", sample, "", 401, nil)
	f.call("GET", "agents/1/metrics?hours=12", nil, "", 400, nil)
	f.call("GET", "agents/3/metrics", nil, "", 404, nil)
	f.call("POST", "agent/metrics", sample, token, 200, nil)
	f.call("POST", "agent/metrics", object{"agentId": 1, "cpuPercent": 4, "gpuStatus": "unsupported"}, other, 400, nil)
	f.call("POST", "agent/metrics", object{"at": 1, "cpuPercent": 4, "gpuStatus": "unsupported"}, other, 400, nil)
	// Neither a sample nor a failed update may create or resolve a health signal.
	if f.n("SELECT sum(last_seen) FROM agents") != 0 || f.n("SELECT count(*) FROM alarms") != 0 || f.n("SELECT count(*) FROM logs") != 0 {
		t.Fatal("metrics affected agent state")
	}
	// Old agents may continue syncing without any metric fields.
	f.snapshot(token)
	f.snapshot(other)
	f.h.Close()
	f.s.Close()
	f = start(t, db)
	f.login()
	var overview struct {
		Agents []struct{ Metrics *metricSample }
	}
	f.call("GET", "overview", nil, "", 200, &overview)
	if len(overview.Agents) != 2 || overview.Agents[1].Metrics != nil {
		t.Fatal("wrong agent or missing legacy support", overview)
	}
	m := overview.Agents[0].Metrics
	if m == nil || m.CPU == nil || *m.CPU != 23.5 || m.At <= 0 || m.Memory.Used != 9<<30 || m.Disks[0].Available != 5 || *m.GPUs[0].Percent != 0 {
		t.Fatal(m)
	}
	var history struct {
		Samples  []metricSample
		Interval int64
	}
	f.call("GET", "agents/1/metrics?hours=24", nil, "", 200, &history)
	if len(history.Samples) != 1 || history.Samples[0].At != m.At || history.Interval != 15*minute {
		t.Fatal(history)
	}
	f.call("GET", "agents/2/metrics", nil, "", 200, &history)
	if len(history.Samples) != 0 {
		t.Fatal("cross-agent history")
	}
	f.exec("UPDATE agents SET last_seen=? WHERE id=1", now()-2*minute)
	f.checkOffline(now())
	f.call("POST", "agent/metrics", sample, token, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE agent_id=1 AND resolved IS NULL") != 1 {
		t.Fatal("metrics masked stalled inventory")
	}
}

func TestMetricsValidation(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("box")
	for _, damage := range []func(*model.Metrics){
		func(m *model.Metrics) { *m.CPU = 101 },
		func(m *model.Metrics) { m.Memory.Total = 0 },
		func(m *model.Metrics) { m.Memory.Used = -1 },
		func(m *model.Metrics) { m.Disks[0].Available = 11 },
		func(m *model.Metrics) { m.Disks[0].Mount = "/root/../data" },
		func(m *model.Metrics) { m.Disks = append(m.Disks, m.Disks[0]) },
		func(m *model.Metrics) { m.Disks = make([]model.Disk, model.MaxDisks+1) },
		func(m *model.Metrics) { *m.GPUs[0].Percent = -1 },
		func(m *model.Metrics) { *m.GPUs[0].Temperature = 210 },
		func(m *model.Metrics) { m.GPUs[0].Memory.Used = 10 << 30 },
		func(m *model.Metrics) { m.GPUs = append(m.GPUs, m.GPUs[0]) },
		func(m *model.Metrics) { m.GPUStatus = "unsupported" },
		func(m *model.Metrics) { m.GPUs = nil },
	} {
		sample := metricsFixture()
		damage(&sample)
		f.call("POST", "agent/metrics", sample, key, 400, nil)
	}
	if f.n("SELECT count(*) FROM agent_metrics") != 0 {
		t.Fatal("invalid samples persisted")
	}
	f.call("POST", "agent/metrics", object{"cpuPercent": 0, "gpuStatus": "unavailable"}, key, 200, nil)
	var overview struct {
		Agents []struct{ Metrics *metricSample }
	}
	f.call("GET", "overview", nil, "", 200, &overview)
	m := overview.Agents[0].Metrics
	if m.Memory != nil || m.CPU == nil || *m.CPU != 0 || m.GPUs == nil || m.Disks == nil {
		t.Fatal(m)
	}
}

func TestMetricsHistory(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("machine")
	// Align to a 15 min boundary so all three time ranges can be checked independently.
	base := now()/(15*minute)*(15*minute) - 30*minute
	tx, err := f.s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, offset := range []int64{-1441 * minute, -8 * hour, -2 * hour, 0, 4000, minute, 4 * minute, 5 * minute, 19 * minute} {
		if err := saveMetrics(tx, 1, base+offset, metricsFixture()); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if f.n("SELECT count(*) FROM agent_metrics") != 8 {
		t.Fatal("more than one sample per minute")
	}
	var result struct {
		Interval int64
		Samples  []metricSample
	}
	f.call("GET", "agents/1/metrics", nil, "", 200, &result)
	if len(result.Samples) != 5 || result.Interval != minute || result.Samples[0].At != base+4000 || result.Samples[4].At != base+19*minute {
		t.Fatal(result)
	}
	f.call("GET", "agents/1/metrics?hours=6", nil, "", 200, &result)
	if len(result.Samples) != 4 || result.Samples[1].At != base+4*minute || result.Interval != 5*minute {
		t.Fatal(result)
	}
	f.call("GET", "agents/1/metrics?hours=24", nil, "", 200, &result)
	if len(result.Samples) != 4 || result.Samples[2].At != base+5*minute {
		t.Fatal(result)
	}
	f.call("POST", "agent/metrics", metricsFixture(), key, 200, nil)
	if f.n("SELECT count(*) FROM agent_metrics") != 8 {
		t.Fatal("expired measurements not removed")
	}
}
