package api

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func archiveForPurge(t *testing.T, f *fixture) object {
	t.Helper()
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
	return object{"id": 1, "removed": f.n("SELECT removed FROM agent_state WHERE agent_id=1"), "confirmName": "pilot [#1]", "confirm": true}
}

func TestPurgeLargeResumeAndGuard(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	f := start(t, path)
	watchForTest(t, f, now()-minute)
	f.register("other")
	f.exec(`INSERT INTO sources(id,agent_id,kind,key,name,detail,state) VALUES(2,2,'service','other','worker','','running');
 INSERT INTO logs(source_id,uid,time,level,message) VALUES(2,'keep',10,'info','keep');
 WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<1100)
 INSERT INTO logs(source_id,uid,time,level,message) SELECT 1,x,11,'error','old' FROM n;
 INSERT INTO log_exclusions(log_id,reason) VALUES(2,'excluded');
 INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) VALUES(2,x'ff','error','keep',1,1);
 WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<550)
 INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) SELECT 1,x,'error','old',1,1 FROM n;
 INSERT INTO deliveries(channel,revision,alarm_id,event,occurrences,created,next_at,state,finished)
 SELECT 'webhook',1,id,'opened',1,1,1,'sent',1 FROM alarms`)
	body := archiveForPurge(t, f)
	f.exec(`CREATE TRIGGER block_queue BEFORE INSERT ON audit_events WHEN NEW.action='protection.purge' AND NEW.outcome='running' BEGIN SELECT RAISE(ABORT,'test'); END`)
	f.call("POST", "protection/purge", body, "", 500, nil)
	if f.n("SELECT count(*) FROM archive_purges") != 0 || f.n("SELECT count(*) FROM logs") != 1101 {
		t.Fatal("job started without audit")
	}
	f.exec("DROP TRIGGER block_queue")
	var accepted struct{ Queued bool }
	f.call("POST", "protection/purge", body, "", 202, &accepted)
	if !accepted.Queued {
		t.Fatal("not queued")
	}
	f.call("POST", "protection/purge", body, "", 409, nil)
	if id, err := f.s.purgeStep(t.Context()); err != nil || id != 1 {
		t.Fatal(id, err)
	}
	var info archiveInfo
	f.call("GET", "protection", nil, "", 200, &info)
	if len(info.Retired) != 1 || !info.Retired[0].Purging || info.Retired[0].Deleted != 500 || f.n("SELECT count(*) FROM logs WHERE source_id=1") != 600 {
		t.Fatal(info.Retired)
	}
	f.exec(`UPDATE deliveries SET state='pending',finished=NULL WHERE id=2`)
	if _, err := f.s.purgeStep(t.Context()); err == nil {
		t.Fatal("ignored pending delivery")
	}
	f.exec(`UPDATE deliveries SET state='sent',finished=2 WHERE id=2; UPDATE agents SET name='renamed' WHERE id=1`)
	if _, err := f.s.purgeStep(t.Context()); err == nil || f.n("SELECT count(*) FROM logs WHERE source_id=1") != 600 {
		t.Fatal("ignored new archive identity")
	}
	f.exec(`UPDATE agents SET name='pilot [#1]' WHERE id=1; INSERT INTO logs(source_id,uid,time,level,message) VALUES(2,'live',12,'info','new')`)
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	if f.n("SELECT count(*) FROM audit_events WHERE action='protection.purge' AND outcome='running'") != 1 {
		t.Fatal("lost audit on restart")
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.s.RunPurges(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(10 * time.Second)
	for f.n("SELECT count(*) FROM archive_purges") != 0 {
		if time.Now().After(deadline) {
			t.Fatal("did not finish")
		}
		time.Sleep(time.Millisecond * 10)
	}
	for q, n := range map[string]int{
		"SELECT count(*) FROM logs":                   2,
		"SELECT count(*) FROM logs WHERE source_id=2": 2,
		"SELECT count(*) FROM agents WHERE id=1":      0,
		"SELECT count(*) FROM alarms":                 1,
		"SELECT count(*) FROM deliveries":             1,
		"SELECT count(*) FROM audit_events WHERE action='protection.purge' AND target_id=1 AND outcome='success' AND finished>0": 1,
		"SELECT count(*) FROM pragma_foreign_key_check": 0,
		"SELECT log_floor>=1101 FROM archive_settings":  1,
	} {
		if got := f.n(q); got != n {
			t.Errorf("%s got %d want %d", q, got, n)
		}
	}
}

func TestPurgeBoundedByBytes(t *testing.T) {
	f := start(t, ":memory:")
	watchForTest(t, f, now()-minute)
	f.exec(`WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<10)
 INSERT INTO logs(source_id,uid,time,level,message) SELECT 1,x,1,'error',zeroblob(1048576) FROM n`)
	f.call("POST", "protection/purge", archiveForPurge(t, f), "", 202, nil)
	if _, err := f.s.purgeStep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if f.n("SELECT count(*) FROM logs") != 2 {
		t.Fatal("unbounded delete")
	}
}

func TestArchivePurgeLoad(t *testing.T) {
	if os.Getenv("LOGSCOPE_PURGE_LOAD") != "1" {
		t.Skip("opt-in million row archive")
	}
	f := start(t, filepath.Join(t.TempDir(), "pilot.db"))
	watchForTest(t, f, now()-minute)
	f.register("other")
	f.exec(`INSERT INTO sources(id,agent_id,kind,key,name,detail,state) VALUES(2,2,'service','other','worker','','running');
 WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<1000000)
 INSERT INTO logs(source_id,uid,time,level,message) SELECT 1,x,100000+x,'info','old' FROM n;
 WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM n WHERE x<200000)
 INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen,resolved) SELECT 1,x,'error','closed',1,x,x FROM n;
 INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) VALUES(2,x'01','error','live',1,1)`)
	rows, err := f.s.readers.Query("EXPLAIN QUERY PLAN SELECT id FROM alarms WHERE resolved IS NULL ORDER BY last_seen DESC,id DESC LIMIT 101")
	if err != nil {
		t.Fatal(err)
	}
	var plan string
	for rows.Next() {
		var a, b, c int
		var detail string
		if err = rows.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail
	}
	if err = rows.Close(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "open_alarms_latest") {
		t.Fatal(plan)
	}
	start := time.Now()
	for range 20 {
		var response struct{ Rows []object }
		f.call("GET", "alarms", nil, "", 200, &response)
		if len(response.Rows) != 1 {
			t.Fatal("open count")
		}
	}
	t.Logf("Open alarm 20-request mean %s, %s", time.Since(start)/20, plan)
	body := archiveForPurge(t, f)
	start = time.Now()
	f.call("POST", "protection/purge", body, "", 202, nil)
	t.Logf("Queue commit %s", time.Since(start))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); f.s.RunPurges(ctx) }()
	defer func() { cancel(); <-done }()
	var latencies []time.Duration
	for f.n("SELECT count(*) FROM archive_purges") != 0 {
		if time.Since(start) > 2*time.Minute {
			t.Fatal("timeout")
		}
		begin := time.Now()
		f.exec(`INSERT INTO logs(id,source_id,uid,time,level,message) VALUES((SELECT max(log_floor,coalesce((SELECT max(id) FROM logs),0))+1 FROM archive_settings),2,?,1,'info','other')`, len(latencies))
		latencies = append(latencies, time.Since(begin))
		time.Sleep(10 * time.Millisecond)
	}
	slices.Sort(latencies)
	if len(latencies) < 2 || f.n("SELECT count(*) FROM logs") != len(latencies) || f.n("SELECT count(*) FROM alarms") != 1 {
		t.Fatal("wrong data")
	}
	t.Logf("Purge %s, %d concurrent writes, p95 %s, max %s", time.Since(start), len(latencies), latencies[len(latencies)*95/100], latencies[len(latencies)-1])
}
