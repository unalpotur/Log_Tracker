package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

const personalPassword = "test-account-only-789"

func (f *fixture) signIn(username, password string, status int) *fixture {
	f.t.Helper()
	jar, _ := cookiejar.New(nil)
	other := &fixture{f.t, f.s, &http.Client{Jar: jar}, f.h}
	other.call("POST", "login", object{"username": username, "password": password}, "", status, nil)
	return other
}

func (f *fixture) edit(method, path string, body object, status int) {
	f.t.Helper()
	version := f.n("SELECT version FROM access_state")
	body["version"] = version
	f.call(method, "access/"+path, body, "", status, nil)
	if status == 200 {
		version++
	}
	if f.n("SELECT version FROM access_state") != version {
		f.t.Fatal("access version was not atomic")
	}
}

func userEdit(username, role string, groups ...int) object {
	return object{"username": username, "role": role, "enabled": true, "password": personalPassword, "groupIds": append([]int{}, groups...)}
}

func TestGroupIsolationAndRoles(t *testing.T) {
	t.Setenv("LOGSCOPE_AI_SOCKET", "")
	f := start(t, ":memory:")
	f.s.publicURL = "https://private.test"
	f.login()
	for i := 1; i <= 3; i++ {
		name := fmt.Sprintf("node-%d", i)
		f.register(name)
		for _, q := range []string{
			"INSERT INTO sources(agent_id,kind,key,name,state,detail) VALUES(?, 'docker','abc',?,'running',?)",
			"INSERT INTO logs(source_id,uid,message,time,level) VALUES(?,'one',?,?,'error')",
			"INSERT INTO alarms(source_id,fingerprint,severity,message,first_seen,last_seen) VALUES(?,'one','error',?,?3,?3)",
			"INSERT INTO alarms(agent_id,category,fingerprint,severity,message,first_seen,last_seen) VALUES(?,'gpu_driver','gpu','error',?,?3,?3)",
		} {
			if _, err := f.s.db.Exec(q, i, name, now()-100); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.edit("POST", "groups", object{"name": "Batı", "agentIds": []int{1}}, 200)
	f.edit("POST", "groups", object{"name": "Doğu", "agentIds": []int{2}}, 200)
	f.edit("POST", "users", userEdit("okuyan", "viewer", 1), 200)
	f.edit("POST", "users", userEdit("operator", "operator", 1), 200)
	f.edit("POST", "users", userEdit("both", "viewer", 1, 2), 200)
	f.edit("POST", "users", userEdit("none", "viewer"), 200)
	viewer := f.signIn("OKUYAN", personalPassword, 200)
	operator := f.signIn("operator", personalPassword, 200)
	both := f.signIn("both", personalPassword, 200)
	none := f.signIn("none", personalPassword, 200)
	for client, n := range map[*fixture]int{f: 3, both: 2, viewer: 1, operator: 1, none: 0} {
		var summary struct {
			Agents           []struct{ Name, Group string }
			Alarms           []object
			Open, HealthOpen int
			Buckets          []struct{ Total, Errors int }
			InstallURL       string
			User             identity
		}
		client.call("GET", "overview", nil, "", 200, &summary)
		total, errs := 0, 0
		for _, item := range summary.Buckets {
			total += item.Total
			errs += item.Errors
		}
		if len(summary.Agents) != n || summary.Open != 2*n || summary.HealthOpen != n || len(summary.Alarms) != min(4, 2*n) || total != n || errs != n || summary.User.Username == "" || (n != 3 && summary.InstallURL != "") {
			t.Fatalf("bad scope for %s: %d agents %d logs %d alarms", summary.User.Username, len(summary.Agents), total, summary.Open)
		}
		if n == 1 && (summary.Agents[0].Group != "Batı" || summary.Agents[0].Name != "node-1") {
			t.Fatal("wrong group")
		}
		for _, path := range []string{"logs", "alarms?category=health", "alarms?category=log"} {
			var list struct{ Rows []struct{ AgentID int } }
			client.call("GET", path, nil, "", 200, &list)
			if len(list.Rows) != n {
				t.Fatal(path, list)
			}
			for _, row := range list.Rows {
				if row.AgentID > n {
					t.Fatal("wrong scope", list)
				}
			}
		}
	}
	for _, c := range []*fixture{viewer, operator} {
		for _, path := range []string{"access", "notifications", "protection", "analysis/settings", "agents/1/maintenance", "installs/fake"} {
			c.call("GET", path, nil, "", 403, nil)
		}
		for _, path := range []string{"agents", "agents/1/rotate", "agents/1/maintenance", "access/groups", "access/users", "installs", "installs/host-key", "analysis/test", "protection/cleanup", "notifications/email/test"} {
			c.call("POST", path, object{}, "", 403, nil)
		}
		c.call("PUT", "access/users/1", object{}, "", 403, nil)
		c.call("DELETE", "access/groups/1", object{}, "", 403, nil)
		for _, path := range []string{"logs?id=2", "logs?source=2", "logs?agent=3", "alarms?id=4", "alarms?agent=2", "alarms?source=2"} {
			var list struct {
				Rows []object
				More bool
			}
			c.call("GET", path, nil, "", 200, &list)
			if len(list.Rows) != 0 || list.More {
				t.Fatal("direct id access", path)
			}
		}
		for _, path := range []string{"agents/1/metrics", "agents/1/sources", "sources/1/replacements"} {
			c.call("GET", path, nil, "", 200, nil)
		}
		for _, path := range []string{"agents/2/metrics", "agents/2/sources", "sources/2/replacements", "agents/3/sources"} {
			c.call("GET", path, nil, "", 404, nil)
		}
	}
	viewer.call("PATCH", "sources/1", object{"tracked": true}, "", 403, nil)
	viewer.call("POST", "alarms/resolve", object{"ids": []int{1}}, "", 403, nil)
	operator.call("POST", "alarms/resolve", object{"ids": []int{1, 3}}, "", 409, nil)
	operator.call("POST", "alarms/resolve", object{"ids": []int{1, 2}}, "", 409, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NOT NULL") != 0 {
		t.Fatal("mixed bulk selection changed alarms")
	}
	for _, path := range []string{"rules/preview", "alarms/1/resolve", "alarms/1/analyze", "logs/1/analyze"} {
		viewer.call("POST", path, object{}, "", 403, nil)
	}
	operator.call("PATCH", "sources/2", object{"tracked": true}, "", 404, nil)
	operator.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	for _, path := range []string{"logs/2/analyze", "alarms/3/analyze", "alarms/4/analyze", "alarms/3/resolve"} {
		operator.call("POST", path, object{}, "", 404, nil)
	}
	for _, path := range []string{"logs/1/analyze", "alarms/1/analyze", "alarms/2/analyze", "alarms/1/resolve"} {
		operator.call("POST", path, object{}, "", 200, nil)
	}
	if f.n("SELECT count(*) FROM sources WHERE tracked=1") != 1 || f.n("SELECT count(*) FROM alarms WHERE resolved IS NOT NULL") != 1 {
		t.Fatal("unauthorized mutation")
	}
	noStream := none.openStream("", "")
	nextFrame(t, noStream, 0, 0, true, false)
	stream := viewer.openStream("", "")
	rows := nextFrame(t, stream, 1, 1, true, false)
	if rows[0].Message != "node-1" {
		t.Fatal("stream leaked data")
	}
	f.edit("PUT", "groups/1", object{"name": "Batı", "agentIds": []int{}}, 200)
	remaining, err := io.ReadAll(stream)
	if err != nil || string(remaining) != "event: signedout\ndata: {}\n\n" {
		t.Fatal("stream not revoked", err, string(remaining))
	}
	for _, c := range []*fixture{viewer, operator, both} {
		c.call("GET", "overview", nil, "", 401, nil)
	}
	none.call("GET", "session", nil, "", 200, nil)
	f.signIn("operator", personalPassword, 200).call("GET", "agents/1/sources", nil, "", 404, nil)
}

func TestFourCharacterPasswordMinimum(t *testing.T) {
	if s, err := Open(":memory:", "ş12", false); err == nil {
		s.Close()
		t.Fatal("three characters must fail even when they use four bytes")
	}
	s, err := Open(":memory:", "1234", false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h := httptest.NewServer(s.Handler(nil))
	defer h.Close()
	f := (&fixture{t: t, s: s, h: h}).signIn("admin", "1234", 200)

	req := userEdit("test.user", "viewer")
	req["password"] = "ş12"
	f.edit("POST", "users", req, 400)
	req["password"] = "ş123"
	f.edit("POST", "users", req, 200)
	member := f.signIn("test.user", "ş123", 200)
	member.call("PUT", "session/password", object{"current": "ş123", "password": "123"}, "", 400, nil)
	member.call("PUT", "session/password", object{"current": "ş123", "password": "4567"}, "", 200, nil)
	f.signIn("test.user", "4567", 200)

	req["password"] = "abc"
	f.edit("PUT", "users/1", req, 400)
	req["password"] = "abcd"
	f.edit("PUT", "users/1", req, 200)
	f.signIn("test.user", "abcd", 200)
}

func TestAccountLifecycleAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "access.db")
	f := start(t, path)
	f.call("GET", "access", nil, "", 401, nil)
	f.login()
	f.register("alpha")
	f.edit("POST", "groups", object{"name": "A", "agentIds": []int{1}}, 200)
	f.edit("POST", "groups", object{"name": "B", "agentIds": []int{}}, 200)
	f.edit("PUT", "groups/1", object{"name": "renamed", "agentIds": []int{123}}, 409)
	f.edit("PUT", "groups/2", object{"name": "B", "agentIds": []int{1}}, 409)
	f.edit("POST", "groups", object{"name": "a", "agentIds": []int{}}, 409)
	f.edit("DELETE", "groups/1", object{}, 409)
	f.edit("POST", "users", userEdit("admin", "viewer"), 400)
	f.edit("POST", "users", userEdit("bad", "owner"), 400)
	f.edit("POST", "users", userEdit("bad", "admin", 1), 400)
	f.edit("POST", "users", userEdit("bad", "viewer", 1, 99), 409)
	req := userEdit("ali", "operator", 2)
	req["password"] = "abc"
	f.edit("POST", "users", req, 400)
	req["password"] = personalPassword
	f.edit("POST", "users", req, 200)
	f.edit("POST", "users", req, 409)
	f.edit("POST", "users", userEdit("merkez", "admin"), 200)
	f.edit("DELETE", "groups/2", object{}, 409)
	f.edit("DELETE", "users/1", object{}, 409)
	f.call("PUT", "access/users/1", req, "", 409, nil)
	f.edit("DELETE", "users/0", object{}, 404)
	f.call("PUT", "session/password", object{}, "", 403, nil)
	other := f.signIn("merkez", personalPassword, 200)
	other.edit("PUT", "users/2", userEdit("merkez", "viewer"), 409)
	var raw json.RawMessage
	other.call("GET", "access", nil, "", 200, &raw)
	if strings.Contains(string(raw), "password") || strings.Contains(string(raw), personalPassword) {
		t.Fatal("password field escaped")
	}
	var list struct {
		Users  []panelUser
		Groups []customerGroup
	}
	if err := json.Unmarshal(raw, &list); err != nil || len(list.Users) != 3 || len(list.Groups) != 2 || list.Groups[0].Name != "A" || len(list.Groups[0].AgentIDs) != 1 || len(list.Users[1].GroupIDs) != 1 || list.Users[1].Username != "ali" {
		t.Fatal(err, list)
	}
	if f.n("SELECT count(DISTINCT password_hash) FROM panel_users WHERE length(password_hash)=49") != 2 {
		t.Fatal("missing salt")
	}
	a := f.signIn("ali", personalPassword, 200)
	req["role"] = "viewer"
	delete(req, "password")
	f.edit("PUT", "users/1", req, 200)
	a.call("GET", "session", nil, "", 401, nil)
	a = f.signIn("ali", personalPassword, 200)
	b := f.signIn("ali", personalPassword, 200)
	newPass := "changed-password-xyz"
	a.call("PUT", "session/password", object{"current": "wrong", "password": newPass}, "", 400, nil)
	a.call("PUT", "session/password", object{"current": personalPassword, "password": newPass}, "", 200, nil)
	for _, c := range []*fixture{a, b} {
		c.call("GET", "session", nil, "", 401, nil)
	}
	f.signIn("ali", personalPassword, 401)
	a = f.signIn("ali", newPass, 200)
	req["password"] = personalPassword
	f.edit("PUT", "users/1", req, 200)
	a.call("GET", "overview", nil, "", 401, nil)
	f.signIn("ali", newPass, 401)
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	a = f.signIn("ali", personalPassword, 200)
	var u identity
	a.call("GET", "session", nil, "", 200, &u)
	if u.Role != "viewer" || u.Username != "ali" {
		t.Fatal("restart", u)
	}
	f.signIn("merkez", personalPassword, 200).call("GET", "agents/1/sources", nil, "", 200, nil)
	req["enabled"] = false
	f.edit("PUT", "users/1", req, 200)
	a.call("GET", "overview", nil, "", 401, nil)
	f.signIn("ali", personalPassword, 401)
	f.edit("DELETE", "users/1", object{}, 200)
	f.edit("DELETE", "groups/2", object{}, 200)
	if f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 {
		t.Fatal("broken references")
	}
}

func TestSharedDemoHasNoAccountRoutes(t *testing.T) {
	s, err := Open("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, target := range []string{"GET /access", "GET /session", "PUT /session/password", "POST /access/users", "POST /access/groups"} {
		method, path, _ := strings.Cut(target, " ")
		w := httptest.NewRecorder()
		s.Handler(nil).ServeHTTP(w, httptest.NewRequest(method, "/api/v1"+path, nil))
		if w.Code != 404 {
			t.Fatal(target, w.Code)
		}
	}
}

func TestScopeBeforePaginationAndStreamResume(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	f.register("public")
	f.register("private")
	f.edit("POST", "groups", object{"name": "East", "agentIds": []int{1}}, 200)
	f.edit("POST", "users", userEdit("user", "viewer", 1), 200)
	c := f.signIn("user", personalPassword, 200)
	// Interleave the two machines, then append a full page of private rows.
	// Database row IDs must stay usable as cursors without revealing this tail.
	_, err := f.s.db.Exec(`INSERT INTO sources(id,agent_id,kind,key,name,state,detail)
 SELECT id,id,'service','example','example','running','' FROM agents;
 WITH RECURSIVE nums(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM nums WHERE i<310)
 INSERT INTO logs(id,source_id,uid,time,level,message)
 SELECT i,CASE WHEN i<=210 AND i%2=1 THEN 1 ELSE 2 END,i,i,'info','sample' FROM nums`)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Rows []logRow
		More bool
	}
	c.call("GET", "logs", nil, "", 200, &page)
	if !page.More || len(page.Rows) != 100 || page.Rows[0].ID != 209 || page.Rows[99].ID != 11 {
		t.Fatal("wrong first page")
	}
	c.call("GET", "logs?before=11", nil, "", 200, &page)
	if page.More || len(page.Rows) != 5 || page.Rows[4].ID != 1 {
		t.Fatal("wrong second page")
	}
	stream := c.openStream("", "0")
	for _, row := range append(nextFrame(t, stream, 199, 100, false, true), nextFrame(t, stream, 209, 5, false, false)...) {
		if row.AgentID != 1 {
			t.Fatal("private stream row")
		}
	}
	nextFrame(t, c.openStream("?agent=2", ""), 209, 0, true, false)
	f.edit("PUT", "groups/1", object{"name": "Eastern", "agentIds": []int{1}}, 200)
	c.call("GET", "session", nil, "", 200, nil)
}

func TestFailedPanelLoginLimit(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	f.edit("POST", "users", userEdit("regular", "viewer"), 200)
	for _, name := range []string{"regular", "unknown", "admin", "admin", "admin", "admin", "admin", "admin"} {
		var failure struct{ Error string }
		f.call("POST", "login", object{"username": name, "password": "invalid"}, "", 401, &failure)
		if failure.Error != "Kullanıcı adı veya parola hatalı." {
			t.Fatal("unexpected credential error")
		}
	}
	f.signIn("regular", personalPassword, 429)
	f.signIn("admin", pass, 429)
	f.call("GET", "session", nil, "", 200, nil)
}
