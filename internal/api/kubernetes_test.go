package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func kubeInventory(cluster string) model.Inventory {
	r := &model.KubeResource{Cluster: cluster, Kind: "Deployment", Name: "engine", Namespace: "vision", UID: "deploy-01", Ready: 2, Desired: 2}
	return model.Inventory{Host: "linux", Cluster: &model.KubeCluster{Name: cluster, Namespaces: []string{"vision", "empty"}}, Sources: []model.Source{{Kind: model.Kubernetes, Name: r.Label(), Key: r.Key(), State: "running", Kube: r}}}
}

func TestKubernetesHealth(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	key := f.register("edge")
	inv := kubeInventory("west")
	sync := func() { f.call("POST", "agent/sync", inv, key, 200, nil) }
	sync()
	patch := func(body object, status int) { f.call("PATCH", "sources/1", body, "", status, nil) }
	patch(object{"tracked": true}, 200)
	patch(object{"kubePolicy": kubePolicy{-1, 4}}, 400)
	patch(object{"kubePolicy": kubePolicy{20, 0}}, 400)
	patch(object{"kubePolicy": kubePolicy{15, 4}}, 200)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	f.route("webhook", routingRule{Scope: "source", AgentID: 1, SourceID: 1, Types: []string{"kubernetes"}})
	if !f.previewRoutes(1, 1, "kubernetes")["webhook"] || f.previewRoutes(1, 1, "error")["webhook"] {
		t.Fatal("wrong Kubernetes routing")
	}
	r := inv.Sources[0].Kube
	r.Issues = []string{"Pending", "ReplicaUnavailable"}
	r.Ready = 1
	r.Restarts = 12
	r.RecentRestarts = 3
	sync()
	sync()
	f.deliver(0)
	if f.n("SELECT count(*) FROM kube_health WHERE alarm_id IS NULL") != 2 {
		t.Fatal("early alarm")
	}
	f.exec("UPDATE kube_health SET started=started-16000")
	r.RecentRestarts = 4
	r.Issues = append(r.Issues, "OOMKilled", "CrashLoopBackOff", "ImagePullBackOff")
	sync()
	sync()
	for _, e := range f.deliver(6) {
		if e.Category != "kubernetes" || e.Event != "opened" {
			t.Fatal(e)
		}
	}
	sources := inv.Sources
	inv.Sources = nil
	inv.Cluster.Namespaces = []string{"empty"}
	inv.Cluster.Issue = "Kubernetes vision · okuma yetkisi yok"
	sync()
	f.deliver(0)
	inv.Sources = sources
	inv.Cluster.Namespaces = []string{"vision", "empty"}
	inv.Cluster.Issue = ""
	r.Issues = []string{"OOMKilled"}
	r.RecentRestarts = 0
	r.Ready = 2
	sync()
	for _, e := range f.deliver(5) {
		if e.Event != "recovered" {
			t.Fatal(e)
		}
	}
	r.Issues = nil
	sync()
	f.deliver(1)
	w := f.plan(1, 1, 0)
	r.Issues = []string{"CrashLoopBackOff"}
	sync()
	f.deliver(0)
	r.Issues = nil
	sync()
	f.stop(w.ID, 200)
	f.deliver(0)
	r.Issues = []string{"OOMKilled", "CrashLoopBackOff"}
	sync()
	patch(object{"healthEnabled": false}, 200)
	sync()
	f.deliver(0)
	if f.n("SELECT count(*) FROM kube_health") != 0 || f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 {
		t.Fatal("alarms survived monitoring stop")
	}
	patch(object{"healthEnabled": true, "policy": policy{Threshold: 1, Window: 5, Muted: true}}, 200)
	sync()
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 2 {
		t.Fatal("muted still needs alarm history")
	}
	f.deliver(0)
}

func TestKubernetesOriginIsolation(t *testing.T) {
	t.Setenv("LOGSCOPE_AI_SOCKET", "")
	f := start(t, ":memory:")
	f.login()
	for i, cluster := range []string{"west", "east"} {
		id := int64(i + 1)
		key := f.register(cluster)
		inv := kubeInventory(cluster)
		f.call("POST", "agent/sync", inv, key, 200, nil)
		f.call("PATCH", fmt.Sprintf("sources/%d", id), object{"tracked": true}, "", 200, nil)
		var watches []model.Watch
		f.call("POST", "agent/sync", inv, key, 200, &watches)
		from := watches[0].From
		checkLastLog := func(want int64) {
			t.Helper()
			var sources []struct {
				LastLogAt *int64 `json:"lastLogAt"`
			}
			f.call("GET", fmt.Sprintf("agents/%d/sources", id), nil, "", 200, &sources)
			if len(sources) != 1 || sources[0].LastLogAt == nil || *sources[0].LastLogAt != want {
				t.Fatalf("unexpected last application log time, want %d", want)
			}
		}
		checkLastLog(0)
		origin := model.KubeOrigin{Cluster: cluster, Namespace: "other", WorkloadKind: "Deployment", Workload: "engine", Pod: "engine-1", PodUID: "pod-1", Container: "engine"}
		b := model.Batch{SourceID: id, From: from, To: from + 100, Events: []model.Event{{UID: "line", At: from, Message: "ERROR password=hidden-log", Kube: &origin}}}
		f.call("POST", "agent/batch", b, key, 400, nil)
		origin.Namespace = "vision"
		event := origin
		event.Event = true
		b.Events = append(b.Events, model.Event{UID: "event", At: from + 1, Level: "warning", Message: "Kubernetes olayı · " + cluster + " token=hidden-event", Kube: &event})
		b.Partial = true
		f.call("POST", "agent/batch", b, key, 200, nil)
		b.Partial = false
		f.call("POST", "agent/batch", b, key, 200, nil)
		checkLastLog(from) // The event at from+1 and the read cursor at from+100 are not logs.
		inv.Sources[0].Key = "bogus"
		f.call("POST", "agent/sync", inv, key, 400, nil)
	}
	if f.n("SELECT count(*) FROM kube_records") != 4 {
		t.Fatal("duplicate retry")
	}
	f.edit("POST", "groups", object{"name": "Batı", "agentIds": []int{1}}, 200)
	f.edit("POST", "users", userEdit("testop", "operator", 1), 200)
	op := f.signIn("testop", personalPassword, 200)
	op.call("GET", "agents/2/sources", nil, "", 404, nil)
	op.call("PATCH", "sources/2", object{"tracked": true}, "", 404, nil)
	op.call("POST", "alarms/2/analyze", object{}, "", 404, nil)
	op.call("POST", "logs/3/analyze", object{}, "", 404, nil)
	var page struct{ Rows []logRow }
	op.call("GET", "logs?events=1", nil, "", 200, &page)
	if len(page.Rows) != 1 || !strings.Contains(string(page.Rows[0].Kube), `"cluster":"west"`) || strings.Contains(page.Rows[0].Message, "hidden-") {
		t.Fatal(page)
	}
	rows := nextFrame(t, op.openStream("?events=1", ""), 2, 1, true, false)
	if string(rows[0].Kube) != string(page.Rows[0].Kube) {
		t.Fatal("missing event origin")
	}
	in, _, err := f.s.analysisInput(context.WithValue(t.Context(), identityKey{}, owner), 1, true)
	data, _ := json.Marshal(in)
	if err != nil || strings.Contains(string(data), "hidden-") || strings.Contains(string(data), "east") || !strings.Contains(string(data), "olayı · west") || !strings.Contains(in.Message, "hazır 2/2") {
		t.Fatal(err, string(data))
	}
}

func TestKubernetesMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "phase19.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Split(schema, "CREATE TABLE IF NOT EXISTS kube_sources")[0]
	old = strings.ReplaceAll(old, ",'kubernetes'", "")
	if _, err = db.Exec(old + `
 INSERT INTO agents(id,name,token_hash) VALUES(1,'box',x'01');
 INSERT INTO sources(id,agent_id,kind,key,name,state,detail,tracked,since,cursor) VALUES(7,1,'service','a','a','running','',1,20,30);
 INSERT INTO logs(id,source_id,uid,time,level,message) VALUES(9,7,'x',25,'error','msg');
 INSERT INTO alarms(id,source_id,fingerprint,severity,message,first_seen,last_seen) VALUES(12,7,x'00','error','msg',25,25);
 INSERT INTO deliveries(channel,revision,alarm_id,event,occurrences,created,next_at) VALUES('webhook',1,12,'opened',1,80,80);`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	for range 2 {
		f := start(t, path)
		if f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 || f.n("SELECT count(*) FROM sources s JOIN logs l ON s.id=l.source_id JOIN alarms a ON a.source_id=s.id JOIN deliveries d ON d.alarm_id=a.id WHERE s.id=7 AND l.id=9 AND a.id=12 AND s.tracked=1 AND s.cursor=30 AND d.state='pending'") != 1 {
			t.Fatal("legacy watch or delivery changed")
		}
		f.s.Close()
		f.h.Close()
	}
}
