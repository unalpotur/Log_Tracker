package main

import (
	"database/sql"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"logscope/internal/api"
)

func TestMFAResetFlags(t *testing.T) {
	for _, tc := range []struct {
		args         []string
		run, invalid bool
	}{
		{[]string{"-db", "a.db", "-backup", "save.db"}, false, false},
		{[]string{"-reset-mfa", "admin", "-confirm-reset-mfa", "admin"}, false, true},
		{[]string{"-db", "a.db", "-reset-mfa", ""}, false, true},
		{[]string{"-db", "a.db", "-confirm-reset-mfa", "admin"}, false, true},
		{[]string{"-db", "a.db", "-reset-mfa", "admin", "-confirm-reset-mfa", "admin", "-demo"}, false, true},
		{[]string{"-db", "a.db", "-reset-mfa", "admin", "-confirm-reset-mfa", "admin", "-backup", "test"}, false, true},
		{[]string{"-db", "a.db", "-reset-mfa", "admin", "-confirm-reset-mfa", "admin", "extra"}, false, true},
		{[]string{"-db", "a.db", "-reset-mfa", "admin", "-confirm-reset-mfa", "admin"}, true, false},
	} {
		fs := flag.NewFlagSet("logscope-server", flag.ContinueOnError)
		for _, name := range []string{"db", "backup", "reset-mfa", "confirm-reset-mfa"} {
			fs.String(name, "", "")
		}
		fs.Bool("demo", false, "")
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		if run, err := mfaResetRequested(fs); run != tc.run || (err != nil) != tc.invalid {
			t.Errorf("args %v: run=%t, err=%v", tc.args, run, err)
		}
	}
}

func TestOfflineMFARecovery(t *testing.T) {
	path := filepath.Join(t.TempDir(), "center.db")
	service, err := api.Open(path, "test-password", false)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(`INSERT INTO panel_users(id,username,role,enabled,password_hash) VALUES(1,'operator','operator',1,x'1234');
 INSERT INTO panel_mfa VALUES(0,randomblob(40),randomblob(32),5),(1,randomblob(40),randomblob(32),3)`); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	// Even an idle server with no active read transaction owns the WAL.
	if err = api.ResetMFAOffline(path, "admin", "admin"); err == nil {
		t.Fatal("accepted online reset")
	}
	if err = service.Close(); err != nil {
		t.Fatal(err)
	}
	link := path + ".link"
	if err = os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err = api.ResetMFAOffline(link, "admin", "admin"); err == nil {
		t.Fatal("accepted symlink")
	}
	if err = os.Chmod(path, 0400); err != nil {
		t.Fatal(err)
	}
	if err = api.ResetMFAOffline(path, "admin", "admin"); err == nil {
		t.Fatal("accepted read-only database")
	}
	if err = os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(path + ".notifications.key"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][2]string{{"admin", ""}, {"admin", "operator"}, {"Admin", "Admin"}, {"ghost", "ghost"}, {"", ""}} {
		if err = api.ResetMFAOffline(path, args[0], args[1]); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
	if err = api.ResetMFAOffline(path, "admin", "admin"); err != nil {
		t.Fatal(err)
	}
	if err = api.ResetMFAOffline(path, "admin", "admin"); err == nil {
		t.Fatal("accepted duplicate reset")
	}
	if _, err = os.Stat(path + ".notifications.key"); !os.IsNotExist(err) {
		t.Fatal("recreated notification key")
	}
	check, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	var target, actor string
	var targetID int64
	if err := check.QueryRow("SELECT target_id,target,username FROM audit_events WHERE action='session.mfa' AND actor_id IS NULL AND outcome='success'").Scan(&targetID, &target, &actor); err != nil || targetID != 0 || target != "admin" || actor == "" {
		t.Fatal("missing offline audit", err)
	}
	var count int
	if err = check.QueryRow("SELECT count(*) FROM panel_mfa WHERE user_id=1 AND last_step=3").Scan(&count); err != nil || count != 1 {
		t.Fatal("other user's factor changed")
	}
	if _, err = check.Exec("CREATE TRIGGER fail_audit BEFORE INSERT ON audit_events BEGIN SELECT raise(ABORT, 'blocked'); END"); err != nil {
		t.Fatal(err)
	}
	if err = check.Close(); err != nil {
		t.Fatal(err)
	}
	if err = api.ResetMFAOffline(path, "operator", "operator"); err == nil {
		t.Fatal("accepted unaudited reset")
	}
	restore, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer restore.Close()
	if _, err = restore.Exec("DROP TRIGGER fail_audit"); err != nil {
		t.Fatal(err)
	}
	if err = restore.Close(); err != nil {
		t.Fatal(err)
	}
	if err = api.ResetMFAOffline(path, "operator", "operator"); err != nil {
		t.Fatal("rollback lost second factor", err)
	}
}

func TestOfflineRecoveryRejectsInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "missing")
	for _, name := range []string{"", ":memory:", missing, dir} {
		if err := api.ResetMFAOffline(name, "admin", "admin"); err == nil {
			t.Fatalf("accepted %q", name)
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("created database")
	}
}
