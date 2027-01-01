package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"logscope/internal/analysis"
)

func TestCorrelationRulesAndCustomerScope(t *testing.T) {
	t.Setenv("LOGSCOPE_AI_SOCKET", "")
	f := start(t, ":memory:")
	f.login()
	for i := 1; i <= 5; i++ {
		f.register(fmt.Sprintf("machine-%d", i))
		f.exec(`INSERT INTO sources(agent_id,kind,key,name,state,detail) VALUES(?, 'service','app',?,'running','')`, i, fmt.Sprintf("app-%d", i))
	}
	f.edit("POST", "groups", object{"name": "Batı", "agentIds": []int{1, 2}}, 200)
	f.edit("POST", "groups", object{"name": "Doğu", "agentIds": []int{3}}, 200)
	f.edit("POST", "users", userEdit("member", "operator", 1), 200)
	member := f.signIn("member", personalPassword, 200)
	f.exec(`UPDATE archive_settings SET mask_credentials=0,mask_email=0`)
	f.exec(`INSERT INTO alarms(source_id,category,fingerprint,severity,message,first_seen,last_seen) VALUES
 (1,'log',x'01','error','connection refused node 123',1000000,1000000),
 (3,'log',x'02','error','connection refused node 126',1000000,1000000),
 (4,'log',x'03','error','connection refused node 124',1000000,1000000),
 (5,'log',x'04','error','connection refused node 125',1000000,1000000),
 (2,'log',x'05','error','connection refused node 127',999000,999000),
 (2,'log',x'06','error','connection refused DB_PASS=secret-value owner@site.test',1002000,1002000),
 (1,'log',x'07','error','unrelated failure',1002001,1002001),
 (1,'service_down',x'08','error','stopped',1003000,1003000),
 (1,'log',x'09','error','connection refused before',699999,699999),
 (1,'log',x'0A','error','connection refused after',1300001,1300001)`)
	f.exec(`INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen)
 VALUES(1,'gpu_driver',x'0B','error','driver mismatch',1300000,1300000)`)
	for _, client := range []*fixture{f, member} {
		var out analysis.Result
		client.call("POST", "alarms/1/analyze", object{}, "", 200, &out)
		if out.Engine != "rules" || len(out.Related) != 4 {
			t.Fatal(out)
		}
		for i, want := range []struct {
			id           int64
			match, scope string
			delta        int64
		}{
			{5, "pattern", "group", -1000}, {6, "topic", "group", 2000}, {8, "source_health", "source", 3000}, {11, "machine_health", "agent", 300000},
		} {
			e := out.Related[i]
			if e.ID != want.id || e.Match != want.match || e.Scope != want.scope || e.Delta != want.delta || e.Title == "" {
				t.Fatal(e)
			}
		}
		data, _ := json.Marshal(out)
		if strings.Contains(string(data), "secret-value") || strings.Contains(string(data), "owner@") || !strings.Contains(string(data), "DB_PASS=***") {
			t.Fatal(string(data))
		}
	}
	member.call("POST", "alarms/2/analyze", object{}, "", 404, nil)
	var out analysis.Result
	f.call("POST", "alarms/3/analyze", object{}, "", 200, &out)
	if len(out.Related) != 0 {
		t.Fatal("unassigned machines were linked", out)
	}
	f.exec(`INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen)
 SELECT 1,randomblob(16),'error','connection refused node 2027',1000000,1000000 FROM sources`)
	f.call("POST", "alarms/1/analyze", object{}, "", 200, &out)
	if len(out.Related) != 5 || out.Related[0].ID != 16 || out.Related[4].ID != 12 {
		t.Fatal(out.Related)
	}
	if f.n("SELECT count(*) FROM deliveries") != 0 {
		t.Fatal("analysis created a delivery")
	}
}

func TestCorrelationModelGetsOnlySignals(t *testing.T) {
	req := make(chan string, 1)
	socket := modelSocket(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		req <- string(b)
		respond(w, object{"choices": []object{{"finish_reason": "stop", "message": object{"content": `{"topic":"connection_refused","cause":"Bağlantı reddedilmiş olabilir."}`}}}})
	})
	t.Setenv("LOGSCOPE_AI_SOCKET", socket)
	f := start(t, ":memory:")
	f.login()
	f.register("agent-private")
	f.exec(`INSERT INTO sources(agent_id,kind,key,name,state,detail) VALUES(1,'service','app','app-private','running','')`)
	f.exec(`INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) VALUES
 (1,x'01','error','connection refused',10000,10000),
 (1,x'02','error','connection refused peer-private',12000,12000)`)
	var out analysis.Result
	f.call("POST", "alarms/1/analyze", object{}, "", 200, &out)
	if out.Engine != "ai" || len(out.Related) != 1 || !strings.Contains(out.Related[0].Message, "peer-private") {
		t.Fatal(out)
	}
	body := <-req
	if !strings.Contains(body, "signals") || !strings.Contains(body, `deltaMs\":2000`) || strings.Contains(body, "-private") {
		t.Fatal(body)
	}
}
