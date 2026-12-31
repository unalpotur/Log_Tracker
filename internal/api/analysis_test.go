package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"logscope/internal/analysis"
	"logscope/internal/model"
)

func modelSocket(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: handler}
	go server.Serve(l)
	t.Cleanup(func() { server.Close() })
	return path
}

func TestAnalysisAuthorizationAndScope(t *testing.T) {
	requests := make(chan string, 4)
	socket := modelSocket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected model request")
		}
		raw, _ := io.ReadAll(r.Body)
		requests <- string(raw)
		respond(w, object{"choices": []object{{"finish_reason": "stop", "message": object{"content": `{"topic":"connection_refused","cause":"Bağlantı reddedildi. token=response-secret"}`}}}})
	})
	t.Setenv("LOGSCOPE_AI_SOCKET", socket)
	f := start(t, ":memory:")
	f.call("POST", "alarms/1/analyze", object{}, "", 401, nil)
	f.call("POST", "logs/1/analyze", object{}, "bogus", 401, nil)
	key := watchForTest(t, f, now()-minute)
	f.call("POST", "logs/99/analyze", object{}, "", 404, nil)
	f.call("POST", "alarms/0/analyze", object{}, "", 404, nil)
	for _, bad := range []any{object{"message": "untrusted"}, object{"url": "http://remote"}, nil} {
		f.call("POST", "logs/1/analyze", bad, "", 400, nil)
	}
	f.exec("UPDATE archive_settings SET mask_credentials=0,mask_email=0,mask_fields='tenant_code'")
	f.exec("INSERT INTO sources(id,agent_id,kind,key,name,detail,state) VALUES(2,1,'service','another','another','','running')")
	const at = 1234567890
	f.exec(`INSERT INTO logs(id,source_id,uid,time,level,message) VALUES
 (1,1,'1',?,'info','too old'),(2,1,'2',?,'error','attempt tenant_code=private-company'),
 (3,1,'3',?,'warning','email=alex@example.org'),(4,1,'4',?,'error','ERROR connection refused password=private-password'),
 (5,1,'5',?,'info','ready session_id=private-session'),(6,1,'6',?,'warning','Authorization: Bearer private-bearer'),
 (7,1,'7',?,'warning','too late'),(8,2,'8',?,'error','other source'),(9,1,'9',?,'info','excluded-neighbor'),
 (10,1,'10',?,'error','ERROR connection refused password=private-password')`,
		at-2*minute-1, at-2*minute, at-2000, at, at+1000, at+minute, at+minute+1, at-1, at-1, at)
	f.exec("INSERT INTO log_exclusions(log_id,reason) VALUES(9,'excluded')")
	f.exec(`INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen,occurrences)
 VALUES(1,x'01','error','ERROR connection refused password=private-password',?,?,3)`, at-1, at)
	for _, path := range []string{"alarms/1/analyze", "logs/4/analyze"} {
		var result analysis.Result
		f.call("POST", path, object{}, "", 200, &result)
		if result.Engine != "ai" || result.Topic != "connection_refused" || len(result.Nearby) != 4 || result.Nearby[0].Time != at-2*minute || result.Nearby[3].Time != at+minute {
			t.Fatal(result)
		}
		req := <-requests
		if !strings.Contains(req, "connection refused password=***") || !strings.Contains(req, "tenant_code=***") {
			t.Fatal(req)
		}
		out, _ := json.Marshal(result)
		for _, secret := range []string{key, "private-", "alex@example.org", "response-secret", "other source", "excluded-neighbor", "too old", "too late", "app.service"} {
			if strings.Contains(req, secret) || bytes.Contains(out, []byte(secret)) {
				t.Error("unexpected input or output", secret)
			}
		}
	}
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL AND occurrences=3") != 1 || f.n("SELECT count(*) FROM logs WHERE message LIKE '%private-password%'") != 2 || f.n("SELECT count(*) FROM deliveries") != 0 {
		t.Fatal("analysis changed the archive or incident")
	}
	f.exec("DELETE FROM logs WHERE source_id=1")
	f.call("POST", "logs/4/analyze", object{}, "", 404, nil)
	var result analysis.Result
	f.call("POST", "alarms/1/analyze", object{}, "", 200, &result)
	if result.Engine != "ai" || len(result.Nearby) != 0 {
		t.Fatal(result)
	}
}

func TestAnalysisNoModelForDemoAndNoFollow(t *testing.T) {
	target := modelSocket(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("redirect followed")
	})
	t.Setenv("LOGSCOPE_AI_SOCKET", target)
	s, err := Open(":memory:", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	result := s.analyzer.Explain(t.Context(), analysis.Input{Category: "gpu_driver"})
	if result.Engine != "rules" || result.Reason != "demo" {
		t.Fatal(result)
	}
	// A Unix server cannot redirect the client to a network service or a second endpoint.
	paths := make(chan string, 2)
	path := modelSocket(t, func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		http.Redirect(w, r, "http://localhost/elsewhere", http.StatusTemporaryRedirect)
	})
	a := analysis.New(path, false)
	res := a.Explain(t.Context(), analysis.Input{Category: "agent_offline"})
	if res.Engine != "rules" || res.Reason != "unavailable" || len(paths) != 1 {
		t.Fatal(res)
	}
}

func TestAnalysisReleasesDatabaseAndLimitsInference(t *testing.T) {
	started := make(chan struct{}, 1)
	unblock := make(chan struct{})
	release := sync.OnceFunc(func() { close(unblock) })
	defer release()
	path := modelSocket(t, func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-unblock
		http.Error(w, "model diagnostic not for browser", http.StatusServiceUnavailable)
	})
	t.Setenv("LOGSCOPE_AI_SOCKET", path)
	f := start(t, ":memory:")
	key := watchForTest(t, f, now()-minute)
	f.exec("INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen) VALUES(1,'gpu_driver',x'01','error','NVIDIA',1,1)")
	ready := make(chan analysis.Result, 1)
	go func() {
		var result analysis.Result
		r, err := f.client.Post(f.h.URL+"/api/v1/alarms/1/analyze", "application/json", strings.NewReader("{}"))
		if err == nil {
			defer r.Body.Close()
			json.NewDecoder(r.Body).Decode(&result)
		}
		ready <- result
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("no request")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err := f.s.db.ExecContext(ctx, "INSERT INTO logs(source_id,uid,time,level,message) VALUES(1,'id',1,'info','other')")
	if err != nil {
		t.Fatal("model held the database", err)
	}
	var concurrent analysis.Result
	f.call("POST", "alarms/1/analyze", object{}, "", 200, &concurrent)
	release()
	if concurrent.Engine != "rules" || concurrent.Reason != "busy" || len(concurrent.Nearby) > 0 {
		t.Fatal(concurrent)
	}
	if result := <-ready; result.Engine != "rules" || result.Reason != "unavailable" || result.Topic != "gpu_driver" {
		t.Fatal(result)
	}
	f.call("POST", "agent/sync", model.Inventory{Host: "gpu"}, key, 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 {
		t.Fatal("alarm lost")
	}
}

func TestAnalysisLocalModelPilot(t *testing.T) {
	path := os.Getenv("LOGSCOPE_TEST_AI_SOCKET")
	if path == "" {
		t.Skip("set LOGSCOPE_TEST_AI_SOCKET to test a local model with synthetic logs")
	}
	t.Setenv("LOGSCOPE_AI_SOCKET", path)
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 5000, Events: []model.Event{
		{UID: "one", At: at, Message: "INFO starting database pool token=sample-only"},
		{UID: "two", At: at + 10, Message: "ERROR Database connection limit exceeded"},
	}}, key, 200, nil)
	for _, endpoint := range []string{"logs/2/analyze", "alarms/1/analyze"} {
		var r analysis.Result
		f.call("POST", endpoint, object{}, "", 200, &r)
		if r.Engine != "ai" || r.Topic != "db_pool" || len(r.Steps) < 2 || len(r.Nearby) != 1 ||
			!strings.Contains(r.Nearby[0].Message, "token=***") {
			t.Fatal(r)
		}
		t.Log(endpoint, r.Title, r.Cause)
	}
}

func TestAnalysisRedaction(t *testing.T) {
	m := masker{credentials: true, email: true}
	if strings.Contains(redactAnalysis(m, `{"cookie":"sid=private; lang=tr"}`, 180), "private") {
		t.Fatal("cookie in JSON")
	}
	raw := "token=abc Cookie: sid=def; name=user\n-----BEGIN PRIVATE KEY-----\nghi\n-----END PRIVATE KEY-----\n" + strings.Repeat("ş", 1000)
	v := redactAnalysis(m, raw, 180)
	if !utf8.ValidString(v) || utf8.RuneCountInString(v) != 180 || strings.Contains(v, "abc") || strings.Contains(v, "def") || strings.Contains(v, "ghi") {
		t.Fatal(v)
	}
}

func TestAnalysisManagement(t *testing.T) {
	var tests atomic.Int32
	path := modelSocket(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Error("credentials forwarded")
		}
		switch r.URL.Path {
		case "/logscope/runtime":
			pref := analysis.Selection{Mode: "auto", Model: "model.gguf", Version: 1}
			if r.Method == "PUT" {
				if err := json.NewDecoder(r.Body).Decode(&pref); err != nil {
					t.Error(err)
				}
				if pref.Version != 1 {
					w.WriteHeader(409)
					return
				}
				if pref.Model != "model.gguf" {
					w.WriteHeader(400)
					return
				}
				pref.Version++
			}
			respond(w, analysis.Runtime{Selection: &pref, State: "idle", Models: []analysis.LocalModel{{Name: "model.gguf", Bytes: 12345}}})
		case "/v1/chat/completions":
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), "Database connection limit exceeded") || strings.Contains(string(body), "secret-from-db") {
				t.Error("unexpected model test data")
			}
			tests.Add(1)
			w.Header().Set("X-Logscope-Device", "cpu")
			w.Header().Set("X-Logscope-Model", "model.gguf")
			w.Header().Set("X-Logscope-Fallback", "memory")
			respond(w, object{"choices": []object{{"finish_reason": "stop", "message": object{"content": `{"topic":"db_pool","cause":"Bağlantı havuzu dolmuş olabilir."}`}}}})
		default:
			t.Error("unexpected model endpoint")
		}
	})
	t.Setenv("LOGSCOPE_AI_SOCKET", path)
	f := start(t, ":memory:")
	pref := analysis.Selection{Mode: "cpu", Model: "model.gguf", Version: 1}
	f.call("GET", "analysis/settings", nil, "", 401, nil)
	f.call("PUT", "analysis/settings", pref, "wrong", 401, nil)
	f.call("POST", "analysis/test", object{}, "", 401, nil)
	watchForTest(t, f, now()-minute)
	f.exec("INSERT INTO logs(source_id,uid,time,level,message) VALUES(1,'x',1,'info','secret-from-db')")
	var status analysis.Runtime
	f.call("GET", "analysis/settings", nil, "", 200, &status)
	if status.Selection == nil || status.Selection.Mode != "auto" || len(status.Models) != 1 {
		t.Fatal(status)
	}
	for _, body := range []any{object{"model": "model.gguf", "mode": "auto", "version": 1, "url": "https://remote"}, object{"mode": "other", "model": "model.gguf", "version": 1}, object{"mode": "cpu", "model": "../model.gguf", "version": 1}, object{"mode": "auto", "model": "missing.gguf", "version": 1}, nil} {
		f.call("PUT", "analysis/settings", body, "", 400, nil)
	}
	f.call("PUT", "analysis/settings", pref, "", 200, &status)
	if status.Selection.Version != 2 || status.Selection.Mode != "cpu" {
		t.Fatal(status)
	}
	pref.Version = 7
	f.call("PUT", "analysis/settings", pref, "", 409, nil)
	events := f.audit("category=analysis")
	if len(events) != 7 || events[0].Status != 409 || events[1].Target != "model.gguf" || events[1].Detail != "Çalışma modu CPU" || events[1].Outcome != "success" {
		t.Fatal("model preference was not audited correctly")
	}
	checkAuditPrivacy(t, events, "../model", "https://remote", "missing.gguf", "secret-from-db")
	f.call("POST", "analysis/test", object{"prompt": "arbitrary"}, "", 400, nil)
	var out analysis.Result
	f.call("POST", "analysis/test", object{}, "", 200, &out)
	if out.Engine != "ai" || out.Execution == nil || out.Execution.Model != "model.gguf" || out.Execution.Device != "cpu" || out.Execution.Fallback != "memory" || tests.Load() != 1 {
		t.Fatal(out)
	}
	if f.n("SELECT count(*) FROM alarms") != 0 || f.n("SELECT count(*) FROM logs") != 1 || f.n("SELECT count(*) FROM deliveries") != 0 {
		t.Fatal("model test mutated history")
	}
}

func TestAnalysisLegacyAndDisabled(t *testing.T) {
	path := modelSocket(t, http.NotFound)
	t.Setenv("LOGSCOPE_AI_SOCKET", path)
	f := start(t, ":memory:")
	f.login()
	var r analysis.Runtime
	f.call("GET", "analysis/settings", nil, "", 200, &r)
	if r.State != "external" || r.Selection != nil {
		t.Fatal(r)
	}
	f.call("PUT", "analysis/settings", analysis.Selection{Mode: "auto", Model: "model.gguf", Version: 1}, "", 503, nil)
	f.s.analyzer = analysis.New("", false)
	f.call("GET", "analysis/settings", nil, "", 200, &r)
	if r.State != "disabled" {
		t.Fatal(r)
	}
	f.s.analyzer = analysis.New(filepath.Join(t.TempDir(), "absent.sock"), false)
	f.call("GET", "analysis/settings", nil, "", 200, &r)
	if r.State != "unavailable" {
		t.Fatal(r)
	}
}
