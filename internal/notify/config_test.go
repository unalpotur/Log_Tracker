package notify

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestChannelSecretsAreBoundToDestination(t *testing.T) {
	old := Config{Host: "mail.example.org", Port: 465, Mode: "tls", Username: "account", Password: "mail-fixture", From: "a@example.org", To: "b@example.org"}
	view := old.Public()
	if view.Password != "" || view.Destination("email") != old.To {
		t.Fatal("unsafe SMTP view")
	}
	if c, err := view.Merge("email", old); err != nil || c != old {
		t.Fatal("could not preserve unchanged account")
	}
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Host = "next.example.org" }, func(c *Config) { c.Port = 587 }, func(c *Config) { c.Username = "next" }, func(c *Config) { c.Mode = "starttls" }, func(c *Config) { c.To = "invalid" }, func(c *Config) { c.From = "a@example.org\nCc: b@example.org" },
	} {
		next := view
		mutate(&next)
		if _, err := next.Merge("email", old); err == nil {
			t.Fatal("invalid or changed SMTP destination retained credentials")
		}
	}
	hook := Config{URL: "https://hook.example.org/private/fixture", SigningKey: strings.Repeat("k", 32)}
	public := hook.Public()
	if !public.Signed || public.URL != "" || public.SigningKey != "" || hook.Destination("webhook") != "hook.example.org" {
		t.Fatal("unsafe webhook view")
	}
	same, err := public.Merge("webhook", hook)
	if err != nil || same != hook {
		t.Fatal("no-op webhook edit")
	}
	public.URL = "https://next.example.org"
	if _, err = public.Merge("webhook", hook); err == nil {
		t.Fatal("secret followed URL")
	}
	public.ClearSigningKey = true
	if c, err := public.Merge("webhook", hook); err != nil || c.SigningKey != "" {
		t.Fatal("could not clear signing key")
	}
	for _, u := range []string{"http://example.org", "https://a:b@example.org", "https://example.org#fragment"} {
		if _, err = (Config{URL: u}).Merge("webhook", Config{}); err == nil {
			t.Fatal("invalid URL allowed")
		}
	}
	tg := Config{Token: "123456:" + strings.Repeat("x", 28), Chat: "-12345"}
	if cfg, err := tg.Public().Merge("telegram", tg); err != nil || cfg != tg || cfg.Destination("telegram") != tg.Chat {
		t.Fatal("telegram edit")
	}
	if _, err = (Config{Chat: "invalid"}).Merge("telegram", tg); err == nil {
		t.Fatal("invalid chat")
	}
	if _, err = tg.Merge("other", Config{}); err == nil {
		t.Fatal("invalid channel")
	}
}

func TestPrivateVaultPersistence(t *testing.T) {
	db := filepath.Join(t.TempDir(), "center.db")
	file := db + ".notifications.key"
	if _, err := OpenVault(db, true); err == nil {
		t.Fatal("missing key silently replaced")
	}
	v, err := OpenVault(db, false)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Password: "private-fixture", Token: "bot-fixture", SigningKey: "signing-fixture"}
	data, err := v.Seal("first", cfg)
	view, _ := json.Marshal(cfg.Public())
	if err != nil || bytes.Contains(data, []byte("private-fixture")) || bytes.Contains(view, []byte("fixture")) {
		t.Fatal("plaintext disclosure")
	}
	next, err := OpenVault(db, true)
	if err != nil {
		t.Fatal(err)
	}
	if c, err := next.Read("first", data); err != nil || c != cfg {
		t.Fatal("lost credentials on restart")
	}
	if _, err = next.Read("other", data); err == nil {
		t.Fatal("wrong channel")
	}
	sealed, err := v.SealSecret("totp:12", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = next.OpenSecret("totp:13", sealed); err == nil {
		t.Fatal("wrong account")
	}
	if value, err := next.OpenSecret("totp:12", sealed); err != nil || value != "fixture" {
		t.Fatal("failed account restore")
	}
	if err = os.Chmod(file, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenVault(db, true); err == nil {
		t.Fatal("public key file accepted")
	}
	if err = os.Chmod(file, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Truncate(file, 10); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenVault(db, true); err == nil {
		t.Fatal("incomplete key accepted")
	}
}
