package api

import (
	"bytes"
	"logscope/internal/model"
	"logscope/internal/notify"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
)

func TestDiskAlarmPolicyAndRecovery(t *testing.T) {
	f := start(t, filepath.Join(t.TempDir(), "disk.db"))
	f.login()
	f.register("disk")
	var info archiveInfo
	f.call("GET", "protection", nil, "", 200, &info)
	if info.Storage == nil || info.Storage.Database < 1 || info.Storage.Total < info.Storage.Available {
		t.Fatal("missing center usage")
	}
	policy := diskPolicy{Enabled: true, High: 90, Clear: 92, Minutes: 2}
	f.call("PUT", "agents/1/disk", policy, "", 400, nil)
	policy.Clear = 85
	f.call("PUT", "agents/1/disk", policy, "", 200, nil)
	f.call("PUT", "agents/1/disk", policy, "", 409, nil)
	start := now() - hour
	sample := func(offset int64, values ...int64) {
		t.Helper()
		tx, err := f.s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var disks []model.Disk
		for i, v := range values {
			disks = append(disks, model.Disk{Mount: "/" + strconv.Itoa(i), Memory: model.Memory{Used: v, Total: 100}, Available: 100 - v})
		}
		if err = checkDisks(tx, 1, start+offset*minute, disks); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	sample(0, 92, 10)
	sample(1, 95, 10)
	sample(6, 95, 94)
	sample(7, 95, 94)
	if f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("opened across measurement gap")
	}
	sample(8, 95, 94)
	sample(9, 85, 94)
	sample(10, 84)
	if f.n("SELECT count(*) FROM alarms WHERE category='disk_full' AND resolved IS NULL") != 1 {
		t.Fatal("lost open incident on missing mount")
	}
	sample(11, 84, 84)
	if f.n("SELECT count(*) FROM alarms WHERE resolution='recovered'") != 2 {
		t.Fatal("no recovery")
	}
	sample(12, 90)
	sample(14, 90)
	policy.Version = 1
	policy.Enabled = false
	f.call("PUT", "agents/1/disk", policy, "", 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 1 {
		t.Fatal("open after disable")
	}
}

func TestClockWarningAndRejectDetails(t *testing.T) {
	f := start(t, ":memory:")
	key := watchForTest(t, f, now()-minute)
	send := func(path, body string, status int) http.Header {
		t.Helper()
		r, _ := http.NewRequest("POST", f.h.URL+"/api/v1/agent/"+path, bytes.NewBufferString(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer "+key)
		r.Header.Set("X-Logscope-Time", strconv.FormatInt(now()-5*minute, 10))
		res, err := f.client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != status {
			t.Fatal(res.StatusCode)
		}
		return res.Header
	}
	send("sync", `{"host":"linux","sources":[{"kind":"service","key":"app.service","name":"application"}]}`, 200)
	if f.n("SELECT count(*) FROM agents WHERE issue LIKE '%saat farkı%'") != 1 {
		t.Fatal("silent skew")
	}
	from := f.n("SELECT cursor FROM sources")
	h := send("batch", `{"sourceId":1,"from":`+strconv.Itoa(from)+`,"to":`+strconv.Itoa(from+1)+`,"events":[{}]}`, 400)
	if h.Get("X-Logscope-Reject") != "event" || h.Get("X-Logscope-Index") != "0" {
		t.Fatal(h)
	}
	h = send("batch", `{"from":1,"to":`+strconv.FormatInt(now()+3*minute, 10)+`}`, 400)
	if h.Get("X-Logscope-Reject") != "clock" {
		t.Fatal(h)
	}
}

func TestDiskAlertsSeparateMountsAndRetireMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "volumes.db")
	f := start(t, path)
	f.login()
	f.register("linux")
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	p := diskPolicy{Enabled: true, High: 90, Clear: 85, Minutes: 1}
	f.call("PUT", "agents/1/disk", p, "", 200, nil)
	startAt := now() - 2*day
	tick := func(minutes int64, values ...int64) {
		t.Helper()
		tx, err := f.s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var disks []model.Disk
		for i, v := range values {
			disks = append(disks, model.Disk{Mount: []string{"/", "/data", "/home"}[i], Memory: model.Memory{Used: v, Total: 100}, Available: 100 - v})
		}
		if err = checkDisks(tx, 1, startAt+minutes*minute, disks); err != nil {
			t.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	tick(0, 91, 60)
	tick(1, 91, 60)
	// Recreate a pre-upgrade alert and its original pending delivery.
	f.exec("UPDATE alarms SET fingerprint=?,last_seen=last_seen-? WHERE id=1", digest("disk_full"), 2*day)
	f.exec("DROP TABLE disk_incidents; CREATE UNIQUE INDEX open_agent_health ON alarms(agent_id,category) WHERE resolved IS NULL AND agent_id IS NOT NULL")
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	if f.n("SELECT count(*) FROM alarms WHERE id=1 AND last_seen=(SELECT last_seen FROM disk_samples WHERE mount='/')") != 1 {
		t.Fatal("migration lost last sample time")
	}
	tick(2, 93, 100)
	tick(3, 94, 100)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 2 || f.n("SELECT count(*) FROM alarms WHERE id=1 AND message LIKE '%94%'") != 1 {
		t.Fatal("two independent alarms expected")
	}
	sent := f.deliver(2)
	for i, want := range []notify.DiskStatus{{Mount: "/", Percent: 91}, {Mount: "/data", Percent: 100}} {
		if sent[i].Disk == nil || *sent[i].Disk != want || sent[i].Event != "opened" {
			t.Fatal("wrong mount at opening", i)
		}
	}
	tick(4, 50, 88)
	recovered := f.deliver(1)[0]
	if recovered.Alarm != sent[0].Alarm || recovered.Event != "recovered" || recovered.Disk == nil || recovered.Disk.Percent != 50 {
		t.Fatal("wrong recovery", recovered)
	}
	tick(5, 50)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL AND message LIKE '%/data%88%'") != 1 {
		t.Fatal("hysteresis lost")
	}
	tick(5+24*60, 50)
	f.deliver(0)
	if f.n("SELECT count(*) FROM alarms WHERE resolution='monitoring_stopped'") != 1 || f.n("SELECT count(*) FROM disk_samples") != 0 {
		t.Fatal("missing mount did not expire")
	}
	tick(1500, 91, 96)
	tick(1501, 92, 99)
	p.Version = 1
	p.Enabled = false
	f.call("PUT", "agents/1/disk", p, "", 200, nil)
	if f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 0 || f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 {
		t.Fatal("partial disable")
	}
}
