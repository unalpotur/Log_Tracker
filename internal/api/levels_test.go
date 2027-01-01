package api

import (
	"fmt"
	"logscope/internal/model"
	"logscope/internal/notify"
	"net/url"
	"testing"
)

func TestStructuredAndInferredLevels(t *testing.T) {
	for message, want := range map[string]string{
		`level=info msg="bad error"`: "info", `level="info" msg="alert resolved"`: "info",
		`msg="keep level=fatal private" level=debug`: "info",
		`{"levelname":"INFO","message":"0 failed"}`:  "info",
		`{"log.level":"ERROR"}`:                      "error", `{"log":{"level":"WARN"}}`: "warning",
		`{"level":50,"message":"done"}`: "error", `{"level":60}`: "critical",
		"GET /error HTTP/1.1 200": "info", `server "GET /panic HTTP/2.0" 503`: "error",
		"INFO panic recovered": "info", "E1231 22:04:53.200 problem": "error", "W1121 xxx": "warning",
		"Traceback (most recent call last):": "error", "ValueError: inval": "error", "SEVERE: issue": "error",
		"Segmentation fault": "error", "ÖDEME BAŞARISIZ OLDU": "error", "Kritik: disk dolu": "critical",
	} {
		if got := classify("", message); got != want {
			t.Errorf("%q got %s, want %s", message, got, want)
		}
	}
	if got := classify("critical", "level=info"); got != "critical" {
		t.Fatal(got)
	}
}
func TestTurkishSearchAndRule(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	token := watchForTest(t, f, at)
	r := ruleSet{Mode: "filter", Groups: []ruleGroup{{Join: "all", Conditions: []ruleCondition{{Type: "contains", Value: "başarısız"}, {Type: "contains", Value: "bağlantı"}}}}}
	f.call("PATCH", "sources/1", object{"rules": r}, "", 200, nil)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 1, Events: []model.Event{{UID: "a", At: at, Message: "ÖDEME İŞLEMİ BAŞARISIZ: BAĞLANTI KESİLDİ"}}}, token, 200, nil)
	for _, endpoint := range []string{"logs", "alarms"} {
		for _, q := range []string{"ödeme", "işlemi", "başarısız", "bağlantı", "BAĞLANTİ", "kesildi"} {
			var result struct{ Rows []object }
			f.call("GET", endpoint+"?q="+url.QueryEscape(q), nil, "", 200, &result)
			if len(result.Rows) != 1 {
				t.Errorf("%s missing %s", endpoint, q)
			}
		}
	}
}
func TestInferredCriticalException(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	r := ruleSet{ExcludeInferred: true, Exclude: []ruleCondition{{Type: "contains", Value: "rule"}}}
	for _, item := range [][2]string{{"alert rule evaluated successfully", "excluded"}, {"FATAL rule", "critical"}, {"level=critical rule", "critical"}} {
		var out struct{ Decision string }
		f.call("POST", "rules/preview", object{"rules": r, "message": item[0]}, "", 200, &out)
		if out.Decision != item[1] {
			t.Error(item, out)
		}
	}
}
func TestNormalizeAlertBurst(t *testing.T) {
	if groupKey("id 7d68819c-f00e-4321-8000-2931f9dec768 2026-02-19T12:13:14.567Z 0xFA 555") != "id # # # #" {
		t.Fatal("normalization")
	}
	for _, prefix := range []string{"HTTP ", "status=", `"statusCode": `, `HTTP/1.1" `} {
		if groupKey(prefix+"500") == groupKey(prefix+"404") {
			t.Fatal(prefix)
		}
	}
	f := start(t, ":memory:")
	at := now() - minute
	token := watchForTest(t, f, at)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/test"}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"rules": ruleSet{Normalize: true}}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: at, To: at + 1000}
	for i := range 500 {
		b.Events = append(b.Events, model.Event{UID: fmt.Sprint(i), At: at + int64(i), Message: fmt.Sprintf("ERROR order %d time 09:12:%02d HTTP 500", i, i%60)})
	}
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM logs") != 500 || f.n("SELECT count(*) FROM alarms") != 1 || f.n("SELECT occurrences FROM alarms") != 500 || f.n("SELECT count(*) FROM deliveries") != 1 {
		t.Fatal("burst not grouped")
	}
}

func TestProseFailuresOpenFourAlarms(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/test"}, "", 200, nil)
	batch := model.Batch{SourceID: 1, From: at, To: at + 10}
	for i, message := range []string{
		"Failed to connect to 192.168.1.104:5432",
		"[2026-12-31 18:22:14] ERROR failed to connect to 192.168.1.5",
		"2026-12-31 18:22:14,123 - app - ERROR - failed to connect to 192.168.1.5",
		"Failed to delete order 123",
	} {
		batch.Events = append(batch.Events, model.Event{UID: fmt.Sprint(i), At: at + int64(i), Message: message})
	}
	f.call("POST", "agent/batch", batch, key, 200, nil)
	logs, alarms, jobs := f.n("SELECT count(*) FROM logs WHERE level='error'"), f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL"), f.n("SELECT count(*) FROM deliveries WHERE state='pending'")
	if logs != 4 || alarms != 4 || jobs != 4 {
		t.Fatalf("error logs=%d open alarms=%d pending deliveries=%d", logs, alarms, jobs)
	}
}

func TestHTTPAndLevelBoundaries(t *testing.T) {
	for msg, want := range map[string]string{
		"Failed to get job 321": "error", "Failed to connect /api 192.168.1.1": "error",
		"Trace exporter failed to connect": "error", "Debug endpoint failed": "error",
		"Bilgi servisi başarısız oldu": "error", "Information service crashed": "error",
		"2027-01-01 06:07:08 Bilgi servisi başarısız oldu": "error",
		"2027-01-01 06:07:08 Information service crashed":  "error",
		"Information service crashed level=warning":        "warning",
		"[Bilgi] işlem başarısız":                          "info", "BİLGİ bağlantı başarısız": "info",
		"INFORMATION service crashed": "info", "Information: failed to fetch": "info",
		"2027-01-01 06:07:08 bilgi işlem başarısız": "info",
		"DEBUG query failed":                        "info", "[trace] failed": "info", "debug: failed": "info",
		"GET /failed 200": "info", "GET https://example.org/failed 401": "warning",
		"OPTIONS * HTTP/1.1 204": "info", "CONNECT proxy.example:443 HTTP/1.1 502": "error",
		`proxy "GET /error HTTP/2" 200 876`: "info",
	} {
		if got := classify("", msg); got != want {
			t.Errorf("%q: got %s want %s", msg, got, want)
		}
	}
}

func TestHTTPStatusEndsAndDatedLevels(t *testing.T) {
	for msg, want := range map[string]string{
		"GET /api/orders 500, 12ms": "error", `msg="GET /api/orders 500"`: "error", `{"msg":"GET /api/orders 500","ms":12}`: "error",
		"GET /api/orders 503: unavailable": "error", "GET /api/orders 502; retry": "error", "GET /api/orders 500. Retrying": "error",
		"GET /error 200, 12ms": "info", `"GET /failed HTTP/2.0" 304, 1ms`: "info", "GET /failed 401: unauthorized": "warning",
		// These numbers follow a path but are not status codes.
		"Failed to get /items 200-300": "error", "Failed to get /items 100/500": "error", "GET /model.bin 100% failed": "error",
		"Failed to get /items 250,000 rows": "error", "GET /items 500,000 rows": "info", "Failed to delete /orders 123": "error",
		"Failed to connect /run/app.sock 111: connection refused": "error",
		// A bare level follows a timestamp. Other words and components do not.
		"2027-01-01 03:00:00 debug cache lookup failed": "info", "2027-01-01T03:00:00.123Z trace query failed": "info",
		"2027-01-01 03:00:00,123 Debug lookup failed": "info", "2027-01-01 03:00:00 error debug on": "error",
		"2027-01-01 03:00:00 [debug endpoint] failed": "error", "2027-01-01 03:00:00 debugger failed": "error",
	} {
		if got := classify("", msg); got != want {
			t.Errorf("%q: got %s want %s", msg, got, want)
		}
	}
}

func TestOnlyFailedRequestsOpenAlarms(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	batch := model.Batch{SourceID: 1, From: at, To: at + 10}
	for i, message := range []string{
		"GET /api/orders 500, 12ms",
		`msg="GET /api/orders 502"`,
		"GET /error 200, 12ms",
		"2027-01-01 03:00:00 debug cache lookup failed",
	} {
		batch.Events = append(batch.Events, model.Event{UID: fmt.Sprint(i), At: at + int64(i), Message: message})
	}
	f.call("POST", "agent/batch", batch, key, 200, nil)
	logs, alarms := f.n("SELECT count(*) FROM logs"), f.n("SELECT count(*) FROM alarms WHERE message LIKE '%/api/orders 50%'")
	if logs != 4 || alarms != 2 || f.n("SELECT count(*) FROM alarms") != 2 {
		t.Fatalf("logs=%d failed request alarms=%d all alarms=%d", logs, alarms, f.n("SELECT count(*) FROM alarms"))
	}
}

func TestProseWithAmbiguousLevelsAndHTTPVerbs(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/test"}, "", 200, nil)
	batch := model.Batch{SourceID: 1, From: at, To: at + 10}
	for i, msg := range []string{
		"2027-01-01 03:00:00 Trace exporter failed to connect to 192.168.1.5",
		"2027-01-01 03:00:00 Debug endpoint failed",
		"2027-01-01 03:00:00 Trace exporter level=error msg=\"failed to send spans\"",
		"Failed to get /orders 200: connection refused",
		"Failed to connect /run/app.sock 103: Software caused connection abort",
	} {
		if level := classify("", msg); level != "error" {
			t.Errorf("got %q for %q", level, msg)
		}
		batch.Events = append(batch.Events, model.Event{At: at + int64(i), UID: fmt.Sprint(i), Message: msg})
	}
	f.call("POST", "agent/batch", batch, key, 200, nil)
	if n := f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL"); n != len(batch.Events) {
		t.Errorf("got %d open alarms for %d failures", n, len(batch.Events))
	}
	if n := f.n("SELECT count(*) FROM deliveries WHERE state='pending'"); n != len(batch.Events) {
		t.Errorf("got %d notifications for %d failures", n, len(batch.Events))
	}
}

func TestExplicitLevelsAndRequestContext(t *testing.T) {
	for msg, want := range map[string]string{
		`2027-01-01 03:00:00 debug level=error msg="unexpected EOF"`:   "error",
		`2027-01-01 03:00:00 trace msg="level=error" level="warn"`:     "warning",
		`2027-01-01 03:00:00 trace msg="level=error"`:                  "info",
		"2027-01-01 03:00:00 DEBUG endpoint failed":                    "info",
		"2027-01-01 03:00:00 [trace] exporter failed":                  "info",
		"2027-01-01 03:00:00 Debug: endpoint failed":                   "info",
		"2027-01-01 03:00:00 Trace collector failed to start":          "error",
		"2027-01-01 03:00:00 Trace exporter ready":                     "info",
		"Failed to delete /items 404: database offline":                "error",
		"fatal: failed to connect /run/app.sock 103: connection abort": "critical",
		`gateway-error "GET /failed HTTP/2" 200 500`:                   "info",
		`host=error-node GET /error HTTP/1.1 200`:                      "info",
		`proxy "GET /failed HTTP/2" 200, 42ms`:                         "info",
		"GET /failed 103: Early Hints":                                 "info",
		"GET /error 404: not found":                                    "warning",
		"POST /orders 503: unavailable":                                "error",
	} {
		if got := classify("", msg); got != want {
			t.Errorf("%q: got %s want %s", msg, got, want)
		}
	}
}
