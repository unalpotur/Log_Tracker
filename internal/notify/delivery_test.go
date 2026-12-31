package notify

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWebhookMACAndTelegramRetryAfter(t *testing.T) {
	const key = "example-long-signing-test-value-local"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/example" {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Error(err)
			}
			ts := r.Header.Get("X-Logscope-Timestamp")
			mac := hmac.New(sha256.New, []byte(key))
			mac.Write(append([]byte(ts+"."), body...))
			if len(ts) != 10 || !hmac.Equal([]byte("sha256="+hex.EncodeToString(mac.Sum(nil))), []byte(r.Header.Get("X-Logscope-Signature"))) {
				t.Error("wrong signature")
			}
			return
		}
		if r.Header.Get("X-Logscope-Signature") != "" {
			t.Error("signature outside webhook")
		}
		w.WriteHeader(429)
		fmt.Fprint(w, `{"parameters":{"retry_after":77}}`)
	}))
	defer server.Close()
	sender := localSender(server)
	cfg := Config{URL: server.URL + "/example", SigningKey: key}
	if err := sender.Send(t.Context(), "webhook", cfg, Event{ID: 47}); err != nil {
		t.Fatal(err)
	}
	if !cfg.Public().Signed || cfg.Public().SigningKey != "" {
		t.Fatal("public config")
	}
	if _, err := (Config{URL: "https://new.example.org/hook"}).Merge("webhook", cfg); err == nil {
		t.Fatal("silent key reuse")
	}
	if updated, err := (Config{}).Merge("webhook", cfg); err != nil || updated.SigningKey != key {
		t.Fatal("lost key")
	}
	var rate RetryAfter
	err := sender.Send(t.Context(), "telegram", Config{Token: "1234:" + strings.Repeat("x", 30)}, Event{ID: 48})
	if !errors.As(err, &rate) || rate.Seconds != 77 {
		t.Fatal(err)
	}
}
