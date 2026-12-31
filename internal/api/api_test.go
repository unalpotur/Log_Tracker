package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
	"testing/fstest"
)

const pass = "only-for-http-tests"

type fixture struct {
	t      *testing.T
	s      *Server
	client *http.Client
	h      *httptest.Server
}

func start(t *testing.T, path string) *fixture {
	s, err := Open(path, pass, false)
	if err != nil {
		t.Fatal(err)
	}
	h := httptest.NewServer(s.Handler(fstest.MapFS{}))
	jar, _ := cookiejar.New(nil)
	t.Cleanup(func() { h.Close(); s.Close() })
	return &fixture{t, s, &http.Client{Jar: jar}, h}
}
func (f *fixture) call(method, path string, in any, key string, status int, out any) {
	f.t.Helper()
	b, _ := json.Marshal(in)
	req, _ := http.NewRequest(method, f.h.URL+"/api/v1/"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	reply, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	defer reply.Body.Close()
	raw, err := io.ReadAll(reply.Body)
	if reply.StatusCode != status || err != nil {
		f.t.Fatalf("%s wanted %d, got %d %s", path, status, reply.StatusCode, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			f.t.Fatal(err)
		}
	}
}
func (f *fixture) login() { f.call("POST", "login", object{"password": pass}, "", 200, nil) }
func (f *fixture) register(name string) string {
	var agent struct{ Token string }
	f.call("POST", "agents", object{"name": name}, "", 200, &agent)
	if len(agent.Token) != 43 {
		f.t.Fatal("missing token")
	}
	return agent.Token
}
func TestLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	f := start(t, path)
	f.call("GET", "overview", nil, "", 401, nil)
	f.call("POST", "login", object{"password": "bogus"}, "", 401, nil)
	f.login()
	key := f.register("api-01")
	f.call("POST", "agents", object{"name": "api-01"}, "", 409, nil)
	other := f.register("api-02")
	inv := model.Inventory{Host: "box", Sources: []model.Source{{Kind: "service", Key: "api.service", Name: "api.service"}, {Kind: "docker", Key: "abcd", Name: "queue"}}}
	var watches []model.Watch
	f.call("POST", "agent/sync", inv, "wrong", 401, nil)
	f.call("POST", "agent/sync", inv, key, 200, &watches)
	if len(watches) > 0 {
		t.Fatal("opt-in required")
	}
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	f.call("POST", "agent/sync", inv, key, 200, &watches)
	if len(watches) != 1 || watches[0].Key != "api.service" {
		t.Fatal(watches)
	}
	cursor := watches[0].From
	b := model.Batch{SourceID: 1, From: cursor, To: cursor + 5, Partial: true, Events: []model.Event{
		{UID: "one", At: cursor, Level: "info", Message: "started"},
		{UID: "two", At: cursor + 1, Message: "event"},
		{UID: "three", At: cursor + 2, Message: "ERROR database"},
		{UID: "four", At: cursor + 3, Message: "ERROR database"},
	}}
	f.call("POST", "agent/batch", b, other, 409, nil)
	b.SourceID = 2
	f.call("POST", "agent/batch", b, key, 409, nil)
	b.SourceID = 1
	b.Events[3].At = b.To
	f.call("POST", "agent/batch", b, key, 400, nil)
	var n int
	if err := f.s.db.QueryRow("SELECT COUNT(*) FROM logs").Scan(&n); err != nil || n != 0 {
		t.Fatal("invalid batch must roll back")
	}
	b.Events[3].At = cursor + 3
	f.call("POST", "agent/batch", b, key, 200, nil)
	b.Partial = false
	f.call("POST", "agent/batch", b, key, 200, nil)
	f.call("POST", "agent/batch", b, key, 409, nil)
	var alarms struct {
		Rows []struct {
			Count int
			Level string
		}
	}
	f.call("GET", "alarms", nil, "", 200, &alarms)
	if len(alarms.Rows) != 1 || alarms.Rows[0].Count != 2 {
		t.Fatal(alarms)
	}
	var logs struct{ Rows []struct{ Message string } }
	f.call("GET", "logs", nil, "", 200, &logs)
	if len(logs.Rows) != 4 {
		t.Fatal(logs)
	}
	f.call("GET", "logs?source=1&agent=1&level=error&q=database&before=4", nil, "", 200, &logs)
	if len(logs.Rows) != 1 {
		t.Fatal(logs)
	}
	f.call("POST", "alarms/1/resolve", nil, "", 200, nil)
	f.call("PATCH", "sources/1", object{"rule": "timeout"}, "", 200, nil)
	b.From = b.To
	b.To += 3
	b.Events = []model.Event{{UID: "five", At: b.From, Message: "ERROR database"}, {UID: "six", At: b.From + 1, Message: "TIMEOUT upstream", Level: "info"}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	f.call("GET", "alarms", nil, "", 200, &alarms)
	if len(alarms.Rows) != 2 || alarms.Rows[0].Level != "custom" || alarms.Rows[1].Count != 1 {
		t.Fatal(alarms)
	}
	f.call("GET", "alarms?state=closed", nil, "", 200, &alarms)
	if len(alarms.Rows) != 1 {
		t.Fatal(alarms)
	}
	time.Sleep(10 * time.Millisecond)
	var ov struct {
		Open    int
		Buckets []struct{ Total int }
	}
	f.call("GET", "overview", nil, "", 200, &ov)
	var count int
	for _, bucket := range ov.Buckets {
		count += bucket.Total
	}
	if ov.Open != 2 || count != 6 {
		t.Fatal(ov)
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	f.call("POST", "agent/sync", inv, key, 200, &watches)
	if len(watches) != 1 || watches[0].From != b.To {
		t.Fatal(watches)
	}
	f.call("PATCH", "sources/1", object{"tracked": false}, "", 200, nil)
	f.call("POST", "agent/sync", inv, key, 200, &watches)
	if len(watches) != 0 {
		t.Fatal(watches)
	}
	b.From = b.To
	b.To += 1
	b.Events = nil
	f.call("POST", "agent/batch", b, key, 409, nil)
	f.call("GET", "logs", nil, "", 200, &logs)
	if len(logs.Rows) != 6 {
		t.Fatal(logs)
	}
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	f.call("POST", "agent/sync", inv, key, 200, &watches)
	if len(watches) != 1 || watches[0].From <= b.From {
		t.Fatal(watches)
	}
	f.call("POST", "agents/1/rotate", nil, "", 200, nil)
	f.call("POST", "agent/sync", inv, key, 401, nil)
	f.call("POST", "logout", nil, "", 200, nil)
	f.call("GET", "logs", nil, "", 401, nil)
}
func TestClassify(t *testing.T) {
	for _, test := range [][3]string{
		{"", "INFO ok", "info"}, {"", "fatal: panic", "critical"}, {"", `{"level":"info","message":"no error"}`, "info"},
		{"", `{"severity":"ERR","message":"something"}`, "error"}, {"", "java.lang.NullPointerException: abc", "error"},
		{"error", "veri", "error"}, {"warning", "yavaş", "warning"}, {"", "warning", "warning"},
		{"", "Uyarı: bağlantı yavaş", "warning"}, {"", "java.lang.OutOfMemoryError: heap", "critical"},
	} {
		if level := classify(test[0], test[1]); level != test[2] {
			t.Errorf("%v: %s", test, level)
		}
	}
}
func TestDemoIsIsolated(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "not-created.db"), "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	req := httptest.NewRequest("GET", "http://localhost/api/v1/overview", nil)
	rec := httptest.NewRecorder()
	s.Handler(nil).ServeHTTP(rec, req)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"open":5`) || !strings.Contains(rec.Body.String(), `"healthOpen":1`) {
		t.Fatal(rec.Body.String())
	}
}

func TestNetworkDemoAndPrivateServer(t *testing.T) {
	for _, demo := range []bool{true, false} {
		s, err := Open(":memory:", pass, demo)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		handler := s.Handler(nil)
		for _, path := range []string{"overview", "agent/sync", "agent/batch", "agent/metrics", "login"} {
			method := "POST"
			if path == "overview" {
				method = "GET"
			}
			req := httptest.NewRequest(method, "http://192.0.2.1:17851/api/v1/"+path, nil)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			want := http.StatusForbidden
			if demo {
				want = http.StatusNotFound
				if path == "overview" {
					want = http.StatusOK
				}
			}
			if rec.Code != want {
				t.Errorf("demo=%v path=%s status=%d, expected %d", demo, path, rec.Code, want)
			}
		}
	}
}
