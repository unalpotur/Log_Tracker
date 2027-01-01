package api

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pquerna/otp/totp"
)

func loginFrom(t *testing.T, h http.Handler, peer, forwarded, user, password, code string, want int) http.Header {
	t.Helper()
	raw, err := json.Marshal(object{"username": user, "password": password, "code": code})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "https://panel.test/api/v1/login", bytes.NewReader(raw))
	r.RemoteAddr = net.JoinHostPort(peer, "443")
	r.Header.Set("Content-Type", "application/json")
	if forwarded != "" {
		r.Header.Set("X-Forwarded-For", forwarded)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != want || (want != 200 && w.Header().Get("Set-Cookie") != "") {
		t.Fatalf("login via %s from %s: got %d, want %d", peer, forwarded, w.Code, want)
	}
	return w.Header()
}

func TestDistributedLoginLimitAndRecognizedAddresses(t *testing.T) {
	const proxy, known = "192.0.2.5", "203.0.113.7"
	t.Setenv("LOGSCOPE_TRUSTED_PROXIES", proxy)
	f := start(t, ":memory:")
	h := f.s.Handler(fstest.MapFS{})
	loginFrom(t, h, proxy, known, "", pass, "", 200)
	loginFrom(t, h, proxy, "", "admin", pass, "", 200)
	for i := range 12 {
		loginFrom(t, h, proxy, "198.51.100."+strconv.Itoa(i+1), []string{" AdmIn ", ""}[i%2], "bad", "", 401)
	}
	// Neither the configured proxy without a client address nor a spoofed
	// forwarding header qualifies as a previously authenticated client.
	for _, peer := range []string{proxy, "127.0.0.1", "198.51.100.99"} {
		headers := loginFrom(t, h, peer, "", "admin", pass, "", 429)
		wait, err := strconv.Atoi(headers.Get("Retry-After"))
		if err != nil || wait < 1 || wait > 300 {
			t.Fatalf("unexpected Retry-After: %v", headers.Get("Retry-After"))
		}
	}
	loginFrom(t, h, "198.51.100.99", known, "", pass, "", 429)
	loginFrom(t, h, proxy, known, "ADMIN", pass, "", 200)
	loginFrom(t, h, "::ffff:"+known, "", "admin", pass, "", 200)
	loginFrom(t, h, "198.51.100.99", "", "", pass, "", 429)
	loginFrom(t, h, "198.51.100.99", "", "someone", "bad", "", 401)
	for range 6 {
		loginFrom(t, h, proxy, known, "", "bad", "", 401)
	}
	loginFrom(t, h, proxy, known, "", pass, "", 429)
}

func TestLoginWindowExpiresWithoutExtension(t *testing.T) {
	s := start(t, ":memory:").s
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	at := time.Now()
	for i := range 12 {
		reject, ok := s.signInWindow(httptest.NewRecorder(), "admin", "192.0.2."+strconv.Itoa(i+1), at.Add(time.Duration(i)*time.Second))
		if !ok {
			t.Fatal("account limited too early")
		}
		reject()
	}
	check := func(offset time.Duration, retry string) {
		t.Helper()
		w := httptest.NewRecorder()
		reject, ok := s.signInWindow(w, "", "203.0.113.2", at.Add(offset))
		if ok != (retry == "") || w.Header().Get("Retry-After") != retry {
			t.Fatalf("after %v: allowed=%t, retry=%s", offset, ok, w.Header().Get("Retry-After"))
		}
		if ok {
			reject()
		}
	}
	check(30*time.Second, "270")
	check(5*time.Minute-time.Millisecond, "1")
	check(5*time.Minute, "")
	check(5*time.Minute, "1")
	check(5*time.Minute+time.Second, "")
}

func TestLoginAddressExpiryAndCapacity(t *testing.T) {
	s := start(t, ":memory:").s
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	at := time.Now()
	for i := 1; i <= 8; i++ {
		s.rememberSignIn(owner, "192.0.2."+strconv.Itoa(i), at)
	}
	s.rememberSignIn(owner, "192.0.2.1", at.Add(time.Hour))
	s.rememberSignIn(owner, "192.0.2.9", at.Add(time.Hour))
	now := at.Add(30 * 24 * time.Hour)
	for range 12 {
		s.unfamiliarFailures["admin"] = append(s.unfamiliarFailures["admin"], now.Add(-time.Minute))
	}
	for _, test := range []struct {
		ip   string
		when time.Time
		want bool
	}{
		{"192.0.2.1", now.Add(-time.Second), true},
		{"192.0.2.2", now.Add(-time.Second), false},
		{"192.0.2.3", now.Add(-time.Second), true},
		{"192.0.2.3", now, false},
		{"192.0.2.9", now, true},
	} {
		if _, ok := s.signInWindow(httptest.NewRecorder(), "admin", test.ip, test.when); ok != test.want {
			t.Fatalf("unexpected eligibility for %s at %v", test.ip, test.when)
		}
	}
}

func TestLoginWindowRequiresCompleteMFA(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	var draft struct{ Secret string }
	f.call("POST", "session/mfa/setup", object{"current": pass}, "", 200, &draft)
	code, err := totp.GenerateCode(draft.Secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	var saved struct{ Recovery string }
	f.call("PUT", "session/mfa", object{"enabled": true, "current": pass, "code": code}, "", 200, &saved)
	h := f.s.Handler(fstest.MapFS{})
	for i := range 12 {
		loginFrom(t, h, "192.0.2."+strconv.Itoa(i+1), "", "", pass, "bad-code", 401)
	}
	loginFrom(t, h, "192.0.2.1", "", "", pass, saved.Recovery, 429)
	f.call("POST", "login", object{"password": pass, "code": saved.Recovery}, "", 429, nil)
	if f.n("SELECT count(*) FROM panel_mfa") != 1 {
		t.Fatal("blocked login consumed a recovery code")
	}
}

func TestLoginHistoryClearedOnAccountChange(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	f.edit("POST", "users", userEdit("reader", "viewer"), 200)
	f.signIn("READER", personalPassword, 200)
	f.s.accessMu.Lock()
	for range 12 {
		f.s.unfamiliarFailures["reader"] = append(f.s.unfamiliarFailures["reader"], time.Now())
	}
	f.s.accessMu.Unlock()
	f.signIn("reader", personalPassword, 200)
	f.edit("PUT", "users/1", userEdit("reader", "operator"), 200)
	f.signIn("reader", personalPassword, 429)
}
