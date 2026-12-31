package analysis

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestGuides(t *testing.T) {
	a := New("", false)
	for msg, topic := range map[string]string{
		"BAĞLANTI REDDEDİLDİ":                             "connection_refused",
		"Upstream connection refused":                     "connection_refused",
		"Database connection limit exceeded":              "db_pool",
		"Auth service returned 504 after 15s":             "upstream",
		"Client request timed out":                        "timeout",
		"torch.cuda.OutOfMemoryError: CUDA out of memory": "gpu_memory",
		"OOMKilled": "memory", "disk quota exceeded": "disk_full",
		"listen tcp :8000 bind: address already in use": "address_in_use",
		"lookup cache: no such host":                    "dns", "TLS handshake failure": "tls",
		"Permission denied": "permission", "kimlik doğrulama başarısız": "auth",
		"file not found": "missing_file", "panic: nil pointer": "crash",
		"ValueError: invalid literal for int()": "invalid_data",
		"read-only file system":                 "read_only", "something happened": "unknown",
	} {
		got := a.Explain(t.Context(), Input{Category: "record", Message: msg})
		if got.Topic != topic || got.Engine != "rules" || got.Reason != "disabled" || len(got.Steps) < 2 || got.Title == "" || got.Cause == "" {
			t.Fatalf("%s: %+v", msg, got)
		}
	}
	for _, category := range []string{"agent_offline", "service_down", "container_down", "gpu_driver"} {
		got := New("/tmp/test.sock", true).Explain(t.Context(), Input{Category: category, Message: "connection refused"})
		if got.Topic != category || got.Reason != "demo" {
			t.Fatal(got)
		}
	}
	r := a.Explain(t.Context(), Input{Category: "log", At: 2, Message: "5 dakika içinde en az 3 hata",
		Nearby: []Line{{1, "error", "No space left on device"}, {3, "error", "permission denied"}}})
	if r.Topic != "disk_full" {
		t.Fatal(r)
	}
}

func TestAnalysisEvidence(t *testing.T) {
	a := New("/tmp/test.sock", false)
	a.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
		body := `{"choices":[{"finish_reason":"stop","message":{"content":"{\"topic\":\"dns\",\"cause\":\"Ad çözümleme hatası olabilir.\"}"}}]}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx := t.Context()
	input := Input{Category: "record", Level: "info", Message: "Job done"}
	if r := a.Explain(ctx, input); r.Engine != "rules" || r.Reason != "info" {
		t.Fatal(r)
	}
	input.Message, input.Level = "Dependency failed", "error"
	input.Nearby = []Line{{Level: "info", Message: "testing NXDOMAIN"}}
	if r := a.Explain(ctx, input); r.Engine != "rules" || r.Reason != "invalid" || r.Topic != "unknown" {
		t.Fatal(r)
	}
	input.Nearby[0].Level = "error"
	if r := a.Explain(ctx, input); r.Engine != "ai" || r.Topic != "dns" {
		t.Fatal(r)
	}
}

type testTransport func(*http.Request) (*http.Response, error)

func (fn testTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestModelValidation(t *testing.T) {
	a := New("/tmp/test.sock", false)
	if a.client == nil {
		t.Fatal("no client")
	}
	for _, tc := range []struct{ content, finish, want string }{
		{`{"topic":"disk_full","cause":"Dosya sistemi dolmuş olabilir."}`, "stop", "ai"},
		{`{"topic":"disk_full","cause":"Dosya sistemi dolmuş olabilir."}`, "length", "invalid"},
		{`{"topic":"disk_full","cause":"sudo reboot çalıştırın"}`, "stop", "invalid"},
		{`{"topic":"disk_full","cause":"<script>alert(1)</script>"}`, "stop", "invalid"},
		{`{"topic":"disk_full","cause":"Dosya sistemi dolmuş olabilir.","steps":["run"]}`, "stop", "invalid"},
		{`{"topic":"other","cause":"Ek kontroller gerekebilir."}`, "stop", "invalid"},
		{`{"topic":"dns","cause":"DNS sunucusuna ulaşılamıyor."}`, "stop", "invalid"},
		{"not JSON", "stop", "invalid"},
		{strings.Repeat("x", 33<<10), "stop", "invalid"},
		{"", "timeout", "timeout"},
	} {
		a.client.Transport = testTransport(func(r *http.Request) (*http.Response, error) {
			if tc.finish == "timeout" {
				return nil, context.DeadlineExceeded
			}
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
				"finish_reason": tc.finish, "message": map[string]string{"content": tc.content}}}})
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
		})
		r := a.Explain(t.Context(), Input{Message: "No space left on device"})
		if r.Topic != "disk_full" || r.Engine != tc.want && (r.Engine != "rules" || r.Reason != tc.want) {
			t.Fatal(tc.finish, tc.want, r)
		}
	}
	if got := New("https://example.org/v1", false).Explain(t.Context(), Input{}); got.Reason != "unavailable" {
		t.Fatal(got)
	}
}
