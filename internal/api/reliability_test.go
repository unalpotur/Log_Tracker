package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/notify"
)

func TestConnectionPragmasSurviveReplacement(t *testing.T) {
	f := start(t, filepath.Join(t.TempDir(), "archive.db"))
	db := f.s.db
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	var result int
	err := db.QueryRowContext(ctx, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 100000000) SELECT sum(i) FROM n`).Scan(&result)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("query not cancelled: %v", err)
	}
	db.SetMaxIdleConns(0)
	db.SetMaxIdleConns(1)
	if f.n("PRAGMA foreign_keys") != 1 || f.n("PRAGMA busy_timeout") != 5000 {
		t.Fatal("new connection lost SQLite settings")
	}
}

func TestFailedChannelUpdatePreservesDelivery(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	cfg := notify.Config{Enabled: true, URL: "https://example.org/review"}
	f.call("PUT", "notifications/webhook", cfg, "", 200, nil)
	f.call("POST", "notifications/webhook/test", object{}, "", 202, nil)
	if _, err := f.s.db.Exec(`CREATE TRIGGER mock_write BEFORE UPDATE ON notification_channels BEGIN SELECT RAISE(ABORT,'test-only'); END`); err != nil {
		t.Fatal(err)
	}
	cfg.Enabled = false
	f.call("PUT", "notifications/webhook", cfg, "", 500, nil)
	if f.n("SELECT count(*) FROM notification_channels WHERE enabled=1 AND revision=1") != 1 || f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 1 {
		t.Fatal("failed change modified queue or configuration")
	}
}

func TestMaskCommonCredentials(t *testing.T) {
	for _, input := range []string{
		"DB_PASSWORD=hidden", "POSTGRES_PASSWORD: hidden", "PGPASSWORD=hidden", "spring.datasource.password=hidden", "dbPassword=hidden",
		"aws_secret_access_key=hidden", "AWS_ACCESS_KEY_ID=hidden", `{"private_key":"hidden"}`, "Cookie: a=hidden; b=hidden", "Set-Cookie: hidden",
		"-----BEGIN PRIVATE KEY-----\nhidden\n-----END PRIVATE KEY-----", "eyJhidden.abc.abc", "mysql -u test -phidden", "AKIAABCDEFGHIJKLMNOP",
	} {
		masked := (masker{credentials: true}).apply(input)
		if strings.Contains(masked, "hidden") || !strings.Contains(masked, "***") {
			t.Errorf("unmasked: %q", masked)
		}
		if (masker{}).apply(input) != input {
			t.Errorf("changed with masking off: %q", input)
		}
	}
}

func TestCanceledRequestIsNotDatabaseFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	out := httptest.NewRecorder()
	w := &auditResponse{ResponseWriter: &requestResponse{out, ctx}}
	if !failed(w, errors.New("sql: Rows are closed")) || !failed(out, context.Canceled) || out.Body.Len() != 0 || w.status != 0 {
		t.Fatal("canceled request got a database error response")
	}
	if !failed(out, errors.New("database busy")) || out.Code != http.StatusInternalServerError {
		t.Fatal("unrelated errors must still be reported")
	}
}
