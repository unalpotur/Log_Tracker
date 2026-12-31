package api

import (
	"bytes"
	"logscope/internal/model"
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
	if f.n("SELECT count(*) FROM alarms WHERE resolution='recovered'") != 1 {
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
