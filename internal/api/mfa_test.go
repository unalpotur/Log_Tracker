package api

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pquerna/otp/totp"
)

func TestTwoFactorLifecycleAndRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	f := start(t, path)
	f.login()
	old := f.signIn("admin", pass, 200)
	var draft struct{ Secret string }
	f.call("POST", "session/mfa/setup", object{"current": pass}, "", 200, &draft)
	code, err := totp.GenerateCode(draft.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	body := object{"enabled": true, "current": pass, "code": code}
	old.call("PUT", "session/mfa", body, "", 409, nil)
	var saved struct{ Recovery string }
	f.call("PUT", "session/mfa", body, "", 200, &saved)
	if len(saved.Recovery) < 32 {
		t.Fatal("missing recovery code")
	}
	old.call("GET", "session", nil, "", 401, nil)
	var stored []byte
	if err = f.s.db.QueryRow("SELECT secret FROM panel_mfa").Scan(&stored); err != nil || strings.Contains(string(stored), draft.Secret) {
		t.Fatal("secret stored as plaintext", err)
	}
	if f.n("SELECT count(*) FROM audit_events WHERE instr(detail,'"+saved.Recovery+"') OR instr(detail,'"+draft.Secret+"')") != 0 {
		t.Fatal("credential in audit trail")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.call("POST", "login", object{"password": pass}, "", 401, nil)
	f.call("POST", "login", object{"password": pass, "code": code}, "", 401, nil)
	current, err := totp.GenerateCode(draft.Secret, time.Now().Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	f.call("POST", "login", object{"password": pass, "code": current}, "", 200, nil)
	f.call("POST", "login", object{"password": pass, "code": current}, "", 401, nil)
	f.call("POST", "login", object{"password": pass, "code": saved.Recovery}, "", 200, nil)
	if f.n("SELECT count(*) FROM panel_mfa") != 0 {
		t.Fatal("recovery not consumed")
	}
	f.login()
}
func TestProxyScopeAndAccountDelay(t *testing.T) {
	t.Setenv("LOGSCOPE_TRUSTED_PROXIES", "192.0.2.5,2001:db8::/48")
	f := start(t, ":memory:")
	r := httptest.NewRequest("GET", "https://logs.example.org/healthz", nil)
	r.Header.Set("X-Forwarded-For", "203.0.113.7, 198.51.100.1, 2001:db8::1")
	r.RemoteAddr = "192.0.2.6:4444"
	if f.s.forwarded(r).RemoteAddr != r.RemoteAddr {
		t.Fatal("untrusted peer")
	}
	r.RemoteAddr = "192.0.2.5:4444"
	if f.s.forwarded(r).RemoteAddr != "198.51.100.1:0" {
		t.Fatal("wrong trusted hop")
	}
	for host, want := range map[string]bool{"logs.example.org:443": true, "127.0.0.1": false, "localhost": false} {
		r.Host = host
		rec := httptest.NewRecorder()
		f.s.Handler(fstest.MapFS{}).ServeHTTP(rec, r)
		if (rec.Header().Get("Strict-Transport-Security") != "") != want {
			t.Fatal(host)
		}
	}
	f.s.accessMu.Lock()
	defer f.s.accessMu.Unlock()
	at := time.Now()
	for range 6 {
		if _, ok := f.s.reserveAccount(httptest.NewRecorder(), "Admin", "192.0.2.4", at); !ok {
			t.Fatal("early delay")
		}
	}
	if _, ok := f.s.reserveAccount(httptest.NewRecorder(), "", "192.0.2.4", at); ok {
		t.Fatal("empty login bypass")
	}
	if _, ok := f.s.reserveAccount(httptest.NewRecorder(), "admin", "192.0.2.4", at.Add(16*time.Second)); !ok {
		t.Fatal("unexpected delay")
	}
	if _, ok := f.s.reserveAccount(httptest.NewRecorder(), "admin", "192.0.2.4", at.Add(32*time.Second)); ok {
		t.Fatal("delay did not grow")
	}
	if _, ok := f.s.reserveAccount(httptest.NewRecorder(), "operator", "192.0.2.4", at); !ok {
		t.Fatal("unrelated account blocked")
	}
}

func TestLoginDelayIsIsolatedByResolvedAddress(t *testing.T) {
	t.Setenv("LOGSCOPE_TRUSTED_PROXIES", "192.0.2.5")
	f := start(t, ":memory:")
	handler := f.s.Handler(fstest.MapFS{})
	login := func(peer, xff, pw string, want int) {
		t.Helper()
		r := httptest.NewRequest("POST", "https://panel.test/api/v1/login", strings.NewReader(`{"username":"admin","password":"`+pw+`"}`))
		r.RemoteAddr = peer + ":443"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-For", xff)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d, want %d", w.Code, want)
		}
	}
	for range 6 {
		login("192.0.2.5", "192.0.2.11", "wrong", 401)
	}
	login("192.0.2.5", "192.0.2.11", pass, 429)
	login("192.0.2.5", "192.0.2.12", pass, 200)
	login("192.0.2.11", "192.0.2.12", pass, 429)
	login("192.0.2.13", "", pass, 200)
}

func TestMissingVaultStillRequiresRecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "db")
	f := start(t, path)
	f.exec("INSERT INTO panel_mfa(user_id,secret,recovery,last_step) VALUES(0,?,?,0)", []byte("sealed"), digest("single-use-recovery"))
	f.h.Close()
	f.s.Close()
	if err := os.Rename(path+".notifications.key", path+".saved-key"); err != nil {
		t.Fatal(err)
	}
	f = start(t, path)
	var message struct{ Error string }
	f.call("POST", "login", object{"password": "incorrect"}, "", 401, &message)
	if strings.Contains(message.Error, "kurtarma") {
		t.Fatal("factor information leaked")
	}
	f.call("POST", "login", object{"password": pass, "code": "123456"}, "", 401, &message)
	if !strings.Contains(message.Error, "kurtarma kodu") || f.n("SELECT count(*) FROM panel_mfa") != 1 {
		t.Fatal(message)
	}
	f.call("GET", "session", nil, "", 401, nil)
	f.call("POST", "login", object{"password": pass, "code": "single-use-recovery"}, "", 200, nil)
	if f.n("SELECT count(*) FROM panel_mfa") != 0 || f.n("SELECT count(*) FROM audit_events WHERE action='session.mfa'") != 1 {
		t.Fatal("recovery was not committed")
	}
}
