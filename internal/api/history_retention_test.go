package api

import (
	"database/sql"
	"logscope/internal/model"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryAgesProtectOpenAndPending(t *testing.T) {
	f := start(t, ":memory:")
	watchForTest(t, f, now()-minute)
	f.exec(`INSERT INTO alarms(id,source_id,fingerprint,severity,message,first_seen,last_seen,resolved)
 VALUES(1,1,x'01','error','open',1,1,NULL),(2,1,x'02','error','old',1,1,100),(3,1,x'03','error','pending',1,1,100),(4,1,x'04','error','latest',1,1,100);
 INSERT INTO deliveries(id,channel,revision,alarm_id,event,occurrences,created,next_at,state,finished) VALUES
 (1,'webhook',1,1,'opened',1,1,1,'sent',1),
 (2,'webhook',1,2,'opened',1,1,1,'sent',1),
 (3,'webhook',1,3,'opened',1,1,1,'pending',NULL),
 (4,'webhook',1,4,'opened',1,1,1,'sent',1);
 UPDATE audit_events SET at=1;
 UPDATE audit_events SET outcome='running' WHERE id=1`)
	expire := func(at int64) {
		t.Helper()
		if err := f.s.cleanupExpired(t.Context(), at); err != nil {
			t.Fatal(err)
		}
	}
	expire(now())
	if f.n("SELECT count(*) FROM alarms") != 4 || f.n("SELECT count(*) FROM deliveries") != 4 {
		t.Fatal("default history cleanup")
	}
	settings := object{"alarmDays": 1, "deliveryDays": 2, "auditDays": 1, "version": 1}
	f.call("PUT", "protection/history", settings, "", 400, nil)
	settings["confirm"] = true
	f.call("PUT", "protection/history", settings, "", 200, nil)
	f.call("PUT", "protection/history", settings, "", 409, nil)
	expire(day + 100)
	if f.n("SELECT count(*) FROM alarms") != 4 {
		t.Fatal("inclusive cutoff")
	}
	expire(day + 101)
	if f.n("SELECT count(*) FROM alarms") != 2 || f.n("SELECT count(*) FROM deliveries WHERE alarm_id IS NULL") != 2 || f.n("SELECT count(*) FROM audit_events WHERE at=1") != 1 {
		t.Fatal("wrong history scope")
	}
	expire(3 * day)
	if f.n("SELECT count(*) FROM deliveries WHERE alarm_id IN (1,3)") != 2 || f.n("SELECT count(*) FROM deliveries") != 2 {
		t.Fatal("open or pending deliveries removed")
	}
	f.exec(`INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) VALUES(1,x'05','error','next',5,5)`)
	if f.n("SELECT max(id) FROM alarms") <= 4 {
		t.Fatal("reused an alarm link")
	}
}

func TestPurgeArchivedAgentIsAtomicAndNeverReusesIDs(t *testing.T) {
	f := start(t, ":memory:")
	key := watchForTest(t, f, now()-minute)
	f.exec(`INSERT INTO logs(source_id,uid,time,level,message) VALUES(1,'one',10,'error','old');
 INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) VALUES(1,x'05','error','one',5,5);
 INSERT INTO deliveries(channel,revision,alarm_id,event,occurrences,created,next_at) VALUES('webhook',1,1,'opened',1,1,1);
 INSERT INTO notification_routes(kind,position,scope,types,agent_id,source_id) VALUES('webhook',0,'source','[]',1,1);
 UPDATE notification_routing SET mode='filtered' WHERE kind='webhook';
 INSERT INTO docker_replacements(source_id,old_key,new_key,old_name,new_name,method,changed_at,retired_id) VALUES(1,'k1','k2','x','y','name',5,14)`)
	purge := object{"id": 1, "removed": 2, "confirmName": "pilot", "confirm": true}
	f.call("POST", "protection/purge", purge, "", 409, nil)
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
	var info archiveInfo
	f.call("GET", "protection", nil, "", 200, &info)
	if len(info.Retired) != 1 || info.Retired[0].Name != "pilot [#1]" {
		t.Fatal(info.Retired)
	}
	purge["removed"] = info.Retired[0].Removed
	f.call("POST", "protection/purge", purge, "", 409, nil)
	purge["confirmName"] = info.Retired[0].Name
	f.call("POST", "protection/purge", purge, "", 409, nil)
	f.exec("UPDATE deliveries SET state='sent',finished=20")
	f.exec("CREATE TRIGGER stop_purge BEFORE INSERT ON audit_events WHEN NEW.action='protection.purge' AND NEW.outcome='success' BEGIN SELECT RAISE(ABORT,'test'); END")
	f.call("POST", "protection/purge", purge, "", 500, nil)
	if f.n("SELECT count(*) FROM logs") != 1 {
		t.Fatal("failed audit committed partial purge")
	}
	f.exec("DROP TRIGGER stop_purge")
	f.call("POST", "protection/purge", purge, "", 200, nil)
	f.call("POST", "protection/purge", purge, "", 409, nil)
	for _, table := range []string{"agents", "sources", "logs", "alarms", "deliveries", "agent_state", "docker_replacements", "notification_routes"} {
		if f.n("SELECT count(*) FROM "+table) != 0 {
			t.Fatal(table)
		}
	}
	if f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 || f.n("SELECT count(*) FROM audit_events WHERE action='protection.purge' AND outcome='success'") != 1 || f.n("SELECT count(*) FROM notification_routing WHERE kind='webhook' AND mode='filtered' AND version=2") != 1 {
		t.Fatal("audit or policy")
	}
	inv := model.Inventory{Host: "linux", Sources: []model.Source{{Kind: "service", Key: "app.service", Name: "application"}}}
	f.call("POST", "agent/sync", inv, key, 401, nil)
	f.call("POST", "agent/sync", inv, f.register("pilot"), 200, nil)
	if f.n("SELECT id FROM agents") <= 1 || f.n("SELECT id FROM sources") <= 14 || f.n("SELECT log_floor FROM archive_settings") < 1 {
		t.Fatal("reused identity")
	}
}

func TestHistoryMigrationRetainsDeliveryIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v26.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := strings.ReplaceAll(strings.ReplaceAll(schema, "alarms (\n id INTEGER PRIMARY KEY AUTOINCREMENT", "alarms (\n id INTEGER PRIMARY KEY"), "deliveries (\n id INTEGER PRIMARY KEY AUTOINCREMENT", "deliveries (\n id INTEGER PRIMARY KEY")
	_, err = db.Exec(old + `
 DROP TABLE history_settings;
 INSERT INTO agents(id,name,token_hash) VALUES(17,'live',randomblob(32));
 INSERT INTO alarms(id,agent_id,category,fingerprint,severity,message,first_seen,last_seen) VALUES(93,17,'agent_offline',x'05','error','offline',1,1);
 INSERT INTO deliveries(id,channel,revision,alarm_id,event,occurrences,created,next_at) VALUES(144,'webhook',1,93,'opened',1,1,1)`)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f := start(t, path)
		if f.n("SELECT count(*) FROM deliveries d JOIN alarms a ON d.alarm_id=a.id WHERE d.id=144 AND d.state='pending' AND a.agent_id=17 AND a.id=93") != 1 || f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 || f.n("SELECT count(*) FROM sqlite_sequence WHERE name IN ('alarms','deliveries')") != 2 {
			t.Fatal("migration lost a delivery or reset IDs")
		}
		f.h.Close()
		f.s.Close()
	}
}
