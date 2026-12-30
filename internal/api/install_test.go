package api

import (
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestInstallAccess(t *testing.T) {
	f := start(t, ":memory:")
	f.s.publicURL = "https://center.example"
	blocked := func(f *fixture, status int) {
		f.call("POST", "installs/host-key", object{}, "", status, nil)
		f.call("POST", "installs", object{}, "", status, nil)
		f.call("GET", "installs/missing", nil, "", status, nil)
	}
	blocked(f, 401)
	f.login()
	blocked(f, 403) // Local HTTP still cannot provision a target.
	for _, demo := range []bool{true, false} {
		s, err := Open(":memory:", pass, demo)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		h := httptest.NewTLSServer(s.Handler(nil))
		defer h.Close()
		jar, _ := cookiejar.New(nil)
		client := h.Client()
		client.Jar = jar
		tls := &fixture{t, s, client, h}
		if demo {
			s.publicURL = "https://center.example"
			blocked(tls, 403)
			continue
		}
		blocked(tls, 401)
		tls.login()
		blocked(tls, 403) // No operator-configured address.
		s.publicURL = "https://center.example"
		tls.call("POST", "installs/host-key", object{"ip": "192.168.1.9", "password": "must not be accepted"}, "", 400, nil)
		tls.call("POST", "installs/host-key", object{"ip": "192.168.1.0/24"}, "", 400, nil)
		tls.call("POST", "installs", object{"ip": "192.168.1.9", "username": "pilot", "password": "temporary"}, "", 400, nil)
		tls.call("GET", "installs/missing", nil, "", 404, nil)
		s.mu.Lock()
		s.jobs = map[string]installation{"test": {ID: "test", Stage: "inventory", started: time.Now()}}
		s.mu.Unlock()
		valid := object{"ip": "192.168.1.9", "username": "pilot", "password": "temporary", "fingerprint": "SHA256:" + strings.Repeat("A", 43)}
		tls.call("POST", "installs", valid, "", 409, nil)
		var status object
		tls.call("GET", "installs/test", nil, "", 200, &status)
		if len(status) != 2 || status["stage"] != "inventory" {
			t.Fatalf("unexpected status fields: %v", status)
		}
		for i := 1; i < 12; i++ {
			if !s.allowInstallRequest() {
				t.Fatal("early throttling")
			}
		}
		tls.call("POST", "installs", valid, "", 429, nil)
	}
}

func TestInstallSettings(t *testing.T) {
	s := &Server{demo: true}
	for _, raw := range []string{"http://center.example", "https://0.0.0.0:8443", "https://127.0.0.1", "https://[::1]", "https://localhost", "https://usr:pass@host", "https://host:65536", "https://host/path", "https://host?a=b", "https://host#foo"} {
		if s.SetInstallURL(raw, nil) == nil {
			t.Error("unexpected URL accepted", raw)
		}
	}
	if s.SetInstallURL("https://center.example", []byte("not a certificate")) == nil {
		t.Fatal("unexpected CA accepted")
	}
	if err := s.SetInstallURL("https://center.example:8443/", nil); err != nil || s.publicURL != "https://center.example:8443" {
		t.Fatal(s.publicURL, err)
	}
}
