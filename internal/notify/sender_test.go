package notify

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/textproto"
	"strings"
	"testing"
	"time"
)

func localSender(ts *httptest.Server) *Sender {
	roots := x509.NewCertPool()
	roots.AddCert(ts.Certificate())
	s := NewSender("")
	s.tls.RootCAs = roots
	s.tls.ServerName = "127.0.0.1"
	s.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ts.Listener.Addr().String())
	}
	return s
}
func TestWebAndTelegram(t *testing.T) {
	const testToken = "123456:test-token-only-aaaaaaaaaaaaa"
	seen := make(chan string, 5)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Idempotency-Key") != "logscope-5" {
			t.Error("unexpected request")
		}
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/bot" + testToken + "/sendMessage":
			if data["chat_id"] != "123456" || !strings.Contains(fmt.Sprint(data["text"]), "app.service") {
				t.Error("telegram request")
			}
			seen <- "telegram"
			fmt.Fprint(w, `{"ok":true}`)
		case "/secret/path":
			seen <- "webhook"
			if data["deliveryId"] != float64(5) || data["event"] != "opened" || data["alarmId"] != float64(2) {
				t.Error("webhook payload")
			}
			w.WriteHeader(204)
		case "/redirect":
			http.Redirect(w, r, "/secret/path", http.StatusTemporaryRedirect)
		case "/error":
			http.Error(w, "secret failure", http.StatusServiceUnavailable)
		default:
			t.Error("wrong destination")
		}
	}))
	defer server.Close()
	s := localSender(server)
	e := Event{ID: 5, Alarm: 2, Source: "app.service", Agent: "linux", Count: 3, Level: "error", Event: "opened", Created: time.Now().UnixMilli()}
	for kind, c := range map[string]Config{"telegram": {Token: testToken, Chat: "123456"}, "webhook": {URL: server.URL + "/secret/path"}} {
		if err := s.Send(t.Context(), kind, c, e); err != nil {
			t.Fatal(err)
		}
		if <-seen != kind {
			t.Fatal("wrong transport")
		}
	}
	for _, path := range []string{"/redirect", "/error"} {
		err := s.Send(t.Context(), "webhook", Config{URL: server.URL + path}, e)
		if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), server.URL) {
			t.Fatal("unsafe error response")
		}
	}
	if len(seen) != 0 {
		t.Fatal("followed redirect")
	}
}
func TestTargetPolicy(t *testing.T) {
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "169.254.169.254", "10.0.0.10", "::1", "fd12::5", "100.64.1.2", "::ffff:127.0.0.1"} {
		if public(netip.MustParseAddr(ip).Unmap()) {
			t.Fatal(ip)
		}
	}
	old := Config{Host: "smtp.example.org", Port: 587, Mode: "starttls", From: "sender@example.org", To: "one@example.org", Password: "do-not-forward", Username: "a"}
	changed := old.Public()
	changed.Host = "other.example.org"
	if _, err := changed.Merge("email", old); err == nil {
		t.Fatal("password reused with changed target")
	}
	bad := old
	bad.To += "\r\nBcc: other@example.org"
	if _, err := bad.Merge("email", old); err == nil {
		t.Fatal("header injection")
	}
}

func TestMailTLSAndUpgrade(t *testing.T) {
	ts := httptest.NewTLSServer(http.NotFoundHandler())
	defer ts.Close()
	for _, mode := range []string{"tls", "starttls"} {
		t.Run(mode, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			received := make(chan string, 1)
			go func() {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				secure := mode == "tls"
				if secure {
					conn = tls.Server(conn, ts.TLS.Clone())
				}
				wire := textproto.NewConn(conn)
				wire.PrintfLine("220 localhost ready")
				for {
					line, err := wire.ReadLine()
					if err != nil {
						return
					}
					switch strings.Fields(line)[0] {
					case "EHLO":
						wire.PrintfLine("250-localhost")
						if secure {
							wire.PrintfLine("250 AUTH PLAIN")
						} else {
							wire.PrintfLine("250 STARTTLS")
						}
					case "STARTTLS":
						wire.PrintfLine("220 upgrade")
						conn = tls.Server(conn, ts.TLS.Clone())
						wire = textproto.NewConn(conn)
						secure = true
					case "AUTH":
						if !secure {
							t.Error("authentication before TLS")
							return
						}
						wire.PrintfLine("235 OK")
					case "MAIL", "RCPT":
						wire.PrintfLine("250 OK")
					case "DATA":
						wire.PrintfLine("354 go ahead")
						msg, _ := io.ReadAll(wire.DotReader())
						received <- string(msg)
						wire.PrintfLine("250 accepted")
					case "QUIT":
						wire.PrintfLine("221 bye")
						return
					default:
						wire.PrintfLine("500 unexpected")
					}
				}
			}()
			s := localSender(ts)
			s.dial = func(ctx context.Context, network, addr string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", l.Addr().String())
			}
			c := Config{Mode: mode, Host: "127.0.0.1", Port: 465, Username: "pilot", Password: "test-password", From: "from@example.org", To: "to@example.org"}
			if err = s.Send(t.Context(), "email", c, Event{ID: 1, Event: "test"}); err != nil {
				t.Fatal(err)
			}
			msg := <-received
			if !strings.Contains(msg, "Logscope bağlantı") || strings.Contains(msg, c.Password) {
				t.Fatal("bad email body")
			}
		})
	}
}

func TestHealthNotifications(t *testing.T) {
	for _, tc := range []struct{ category, source, opening, recovery string }{
		{"agent_offline", "", "Ajan çevrimdışı", "Ajan yeniden çevrimiçi"},
		{"gpu_driver", "", "NVIDIA sürüm uyuşmazlığı", "GPU ölçümü normale döndü"},
		{"service_down", "api.service", "Servis çalışmıyor", "Servis yeniden çalışıyor"},
		{"container_down", "payments", "Docker konteyneri çalışmıyor", "Docker konteyneri yeniden çalışıyor"},
	} {
		for event, expected := range map[string]string{"opened": tc.opening, "recovered": tc.recovery} {
			e := Event{Category: tc.category, Agent: "linux", Source: tc.source, Alarm: 7, Event: event, Link: "https://logs.example.org/#alarms"}
			title, body := e.text()
			if !strings.Contains(title, expected) || !strings.Contains(body, "linux") || !strings.Contains(body, tc.source) || !strings.Contains(body, e.Link) || strings.Contains(body, "kayıt") {
				t.Fatal(title, body)
			}
			if tc.source == "" && strings.Contains(body, " / ") {
				t.Fatal("fictional source in agent notification")
			}
		}
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/webhook" {
			var event map[string]any
			if err := json.NewDecoder(r.Body).Decode(&event); err != nil || event["event"] != "recovered" || event["category"] != "agent_offline" || event["source"] != nil {
				t.Error(event, err)
			}
			w.WriteHeader(204)
			return
		}
		var msg struct{ Text string }
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil || !strings.Contains(msg.Text, "Ajan yeniden çevrimiçi") {
			t.Error(msg, err)
		}
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer server.Close()
	s := localSender(server)
	e := Event{ID: 1, Alarm: 2, Agent: "linux", Category: "agent_offline", Event: "recovered"}
	for kind, c := range map[string]Config{"telegram": {Token: "test", Chat: "1"}, "webhook": {URL: server.URL + "/webhook"}} {
		if err := s.Send(t.Context(), kind, c, e); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDiskDetailsInNotification(t *testing.T) {
	for _, key := range []string{"opened", "recovered"} {
		e := Event{Event: key, Category: "disk_full", Agent: "host", Disk: &DiskStatus{Mount: "/data", Percent: 97}}
		_, body := e.text()
		if !strings.Contains(body, "/data · %97") {
			t.Fatal("missing partition or percentage")
		}
	}
}

func TestTelegramSummaryLabels(t *testing.T) {
	e := Event{Summary: 5, Critical: 1, Link: "https://logs.example.org/#alarms?state=all"}
	for _, name := range []string{"worker\nunit", "worker unit", "db.service", strings.Repeat("ğ", 200), "extra"} {
		e.AddSource("node", name)
	}
	_, body := e.text()
	if len(e.Sources) != 3 || len([]rune(e.Sources[2])) != 96 || !strings.Contains(body, "5 yeni alarm, 1 kritik.") || strings.Count(body, "node / worker unit") != 1 || strings.Contains(body, "extra") || !strings.HasSuffix(body, e.Link) {
		t.Fatal(body)
	}
}
