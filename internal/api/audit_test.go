package api

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func (f *fixture) audit(filter string) []auditEvent {
	f.t.Helper()
	var result struct{ Rows []auditEvent }
	f.call("GET", "audit?"+filter, nil, "", 200, &result)
	return result.Rows
}

func TestAuditAccessSnapshotsAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "center.db")
	f := start(t, path)
	f.call("GET", "audit", nil, "", 401, nil)
	f.signIn("untrusted-name", "untrusted-password", 401)
	f.login()
	f.edit("POST", "groups", object{"name": "İstanbul", "agentIds": []int{}}, 200)
	f.edit("POST", "users", userEdit("izleme", "viewer", 1), 200)
	viewer := f.signIn("izleme", personalPassword, 200)
	viewer.call("GET", "audit?q=untrusted-query", nil, "", 403, nil)
	viewer.call("PATCH", "sources/78", object{"tracked": true}, "", 403, nil)
	viewer.call("PUT", "session/password", object{"current": personalPassword, "password": "changed-password"}, "", 200, nil)
	f.edit("PUT", "users/1", userEdit("izleme", "operator"), 200)
	operator := f.signIn("izleme", personalPassword, 200)
	operator.call("GET", "audit", nil, "", 403, nil)
	operator.call("POST", "logout", object{}, "", 200, nil)
	off := userEdit("izleme", "operator")
	off["enabled"] = false
	delete(off, "password")
	f.edit("PUT", "users/1", off, 200)
	f.edit("DELETE", "users/1", object{}, 200)
	f.edit("DELETE", "groups/1", object{}, 200)
	n := f.n("SELECT count(*) FROM audit_events")
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	events := f.audit("")
	if len(events) != n+1 || f.n("SELECT count(*) FROM audit_events") != len(events) {
		t.Fatal("restart lost history or read created events")
	}
	if e := events[len(events)-1]; e.ActorID != nil || e.Username != "" || e.Role != "" || e.Action != "session.login" || e.Status != 401 || e.IP != "127.0.0.1" {
		t.Fatal("failed sign-in was attributed to an unverified identity")
	}
	for _, e := range events {
		if e.Username == "admin" && (e.ActorID == nil || *e.ActorID != 0 || e.Role != "admin") {
			t.Fatal("owner snapshot missing")
		}
		if e.Username == "izleme" && (e.ActorID == nil || *e.ActorID != 1) {
			t.Fatal("lost actor after deletion")
		}
	}
	for _, filter := range []string{"q=istanbul", "q=İSTANBUL"} {
		rows := f.audit(filter)
		if len(rows) != 2 || rows[0].Action != "access.group_delete" || rows[1].Action != "access.group_create" {
			t.Fatal("group search", rows)
		}
	}
	denied := f.audit("q=IZLEME&outcome=rejected")
	if len(denied) != 3 || denied[0].Role != "operator" || denied[2].Role != "viewer" || denied[1].TargetID != 78 || denied[2].Target != "GET /api/v1/audit" {
		t.Fatal("denials", denied)
	}
	users := f.audit("category=access&outcome=success&q=izleme")
	if len(users) != 4 || users[0].TargetID != 1 || users[0].Action != "access.user_delete" || !strings.Contains(users[1].Detail, "Hesap kapalı") || !strings.Contains(users[2].Detail, "Gruplar #1 → Operatör") || !strings.Contains(users[2].Detail, "Parola yenilendi") {
		t.Fatal("account changes", users)
	}
	sessions := f.audit("category=session&q=izleme")
	if len(sessions) != 4 || sessions[0].Action != "session.logout" || sessions[2].Action != "session.password" {
		t.Fatal("session audit", sessions)
	}
	checkAuditPrivacy(t, events, "untrusted", personalPassword, "changed-password", pass, "password_hash")
	demo := maintenanceFixture(t, true)
	demo.call("GET", "audit", nil, "", 404, nil)
	demo.call("POST", "agents", object{"name": "test"}, "", 200, nil)
	if demo.n("SELECT count(*) FROM audit_events") != 0 {
		t.Fatal("demo must not record activity")
	}
}

func checkAuditPrivacy(t *testing.T, events []auditEvent, private ...string) {
	t.Helper()
	raw, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range private {
		if v != "" && strings.Contains(string(raw), v) {
			t.Fatal("private data in audit metadata")
		}
	}
}

func TestAuditOperationsAndRollback(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - 3*day
	token := watchForTest(t, f, at)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 5, Events: []model.Event{{UID: "one", At: at, Message: "ERROR private-log-content"}}}, token, 200, nil)
	f.call("POST", "alarms/1/resolve", object{}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"rule": "private-rule", "healthEnabled": false}, "", 200, nil)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/private-url", Enabled: true}, "", 200, nil)
	f.call("POST", "notifications/webhook/test", object{}, "", 202, nil)
	f.call("DELETE", "notifications/webhook", nil, "", 200, nil)
	f.call("PUT", "protection/masking", object{"version": 1, "credentials": true, "email": true, "fields": []string{"private_field"}}, "", 200, nil)
	f.call("PUT", "protection/retention", object{"version": 1, "days": 2, "automatic": false}, "", 200, nil)
	preview := f.preview(2)
	f.call("POST", "protection/cleanup", preview.confirmation(), "", 200, nil)
	var rotated struct{ Token string }
	f.call("POST", "agents/1/rotate", object{}, "", 200, &rotated)
	f.call("POST", "agents", object{"name": "pilot"}, "", 409, nil)
	f.call("PUT", "notifications/private-route", object{}, "", 404, nil)
	events := f.audit("")
	checkAuditPrivacy(t, events, token, rotated.Token, "private", "example.org", preview.Ticket)
	if len(events) != 14 || events[0].Status != 404 || events[1].Status != 409 || events[2].Action != "agent.rotate" || events[3].Detail != "1 kayıt silindi" || events[6].Action != "notification.delete" || events[7].Detail != "Deneme sıraya alındı" || events[10].Action != "monitoring.resolve" || events[11].Target != "pilot / application" {
		t.Fatal("unexpected audit sequence", events)
	}

	f.exec(`CREATE TRIGGER reject_success BEFORE INSERT ON audit_events WHEN NEW.outcome='success'
 BEGIN SELECT RAISE(ABORT, 'audit write unavailable'); END`)
	f.call("PATCH", "sources/1", object{"tracked": false}, "", 500, nil)
	f.call("POST", "agents", object{"name": "uncommitted"}, "", 500, nil)
	f.edit("POST", "users", userEdit("uncommitted", "viewer"), 500)
	if f.n("SELECT tracked FROM sources") != 1 || f.n("SELECT count(*) FROM agents") != 1 || f.n("SELECT count(*) FROM panel_users") != 0 || len(f.audit("outcome=failed")) != 3 {
		t.Fatal("a successful change escaped rollback")
	}
}

func TestAuditFiltersAndCursor(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	for _, query := range []string{"outcome=no", "category=group*", "before=0", "before=-4", "from=abc", "to=-1", "from=3&to=2", "before=1000000000000000000000", "q=" + strings.Repeat("a", 513)} {
		f.call("GET", "audit?"+query, nil, "", 400, nil)
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.RemoteAddr = "[::1]:3000"
	r.Header.Set("X-Forwarded-For", "192.0.2.11")
	e := auditFor(r, owner, "agent.create")
	e.Target = "test_%"
	for i := 0; i < 103; i++ {
		if _, err := e.insert(f.s.db); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.audit("q=192.0.2.11")) != 0 || len(f.audit("q=%25")) != 100 || len(f.audit("q=_%25x")) != 0 {
		t.Fatal("untrusted IP or wildcard in search")
	}
	f.exec("UPDATE audit_events SET at=id*100")
	var list struct {
		Rows []auditEvent
		More bool
	}
	f.call("GET", "audit?category=agent&q=::1", nil, "", 200, &list)
	if len(list.Rows) != 100 || !list.More || list.Rows[99].ID != 5 {
		t.Fatal("unexpected first page")
	}
	f.register("concurrent")
	f.call("GET", fmt.Sprintf("audit?category=agent&before=%d", list.Rows[99].ID), nil, "", 200, &list)
	if len(list.Rows) != 3 || list.More || list.Rows[0].ID != 4 || list.Rows[2].ID != 2 {
		t.Fatal("cursor skipped or repeated rows")
	}
	if result := f.audit("from=200&to=300"); len(result) != 1 || result[0].ID != 2 {
		t.Fatal("date range must be half-open")
	}
}

func TestAuditJobResults(t *testing.T) {
	f := maintenanceFixture(t, false)
	f.login()
	f.register("127.0.0.1")
	// A local fake SSH endpoint closes immediately without accepting credentials.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.Close()
		}
	}()
	req := object{"ip": "127.0.0.1", "port": listener.Addr().(*net.TCPAddr).Port, "username": "ssh-private", "password": "ssh-secret", "fingerprint": "SHA256:" + strings.Repeat("A", 43)}
	for _, path := range []string{"installs", maintenancePath} {
		var job installation
		if path == maintenancePath {
			req["action"] = "update"
			req["confirm"] = true
		}
		f.call("POST", path, req, "", 202, &job)
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && f.n("SELECT count(*) FROM audit_events WHERE outcome='running'") != 0; {
			time.Sleep(time.Millisecond * 5)
		}
		events := f.audit("outcome=failed")
		if len(events) == 0 || events[0].Finished < events[0].At || events[0].Target != "127.0.0.1" || events[0].Action != map[string]string{"installs": "agent.install", maintenancePath: "agent.update"}[path] {
			t.Fatal("did not finalize job", events)
		}
		checkAuditPrivacy(t, events, job.ID, "ssh-private", "ssh-secret", "SHA256")
	}
	f.call("POST", maintenancePath, object{"action": "retire", "confirm": true, "confirmName": "127.0.0.1"}, "", 200, nil)
	if e := f.audit("category=agent")[0]; e.Action != "agent.retire" || e.Outcome != "success" || e.TargetID != 1 || e.Finished == 0 {
		t.Fatal(e)
	}
}

func TestAuditJobRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.db")
	f := start(t, path)
	f.login()
	for _, stage := range []string{"ready", "pending", "running"} {
		id, err := (auditEvent{Action: "agent.install", Outcome: "running"}).insert(f.s.db)
		if err != nil {
			t.Fatal(err)
		}
		if stage != "running" {
			if err = finishAudit(f.s.db, installation{auditID: id, AgentID: 5}, stage); err != nil {
				t.Fatal(err)
			}
		}
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	rows := f.audit("category=agent")
	if len(rows) != 3 || rows[0].Outcome != "interrupted" || rows[0].Finished == 0 || rows[1].Outcome != "pending" || rows[2].Outcome != "success" || rows[2].TargetID != 5 {
		t.Fatal("recovery lost a result", rows)
	}
}
