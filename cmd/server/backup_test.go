package main

import (
	"database/sql"
	"errors"
	"logscope/internal/api"
	"logscope/internal/snapshot"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBackupOnlineRestore(t *testing.T) {
	folder := t.TempDir()
	live := filepath.Join(folder, "live.db")
	service, err := api.Open(live, "demo-password", false)
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	db, err := sql.Open("sqlite", live)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("INSERT INTO agents(name,token_hash) VALUES('first',randomblob(32))"); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(folder, "backup ?#1")
	if err = os.Mkdir(dest, 0700); err != nil {
		t.Fatal(err)
	}
	name, err := backupDatabase(live, dest)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(name); err != nil || fi.Mode().Perm() != 0600 {
		t.Fatal("backup permissions", err)
	}
	if _, err = os.Stat(name + ".notifications.key"); !os.IsNotExist(err) {
		t.Fatal("key copied")
	}
	if _, err = backupDatabase(live, name); !errors.Is(err, os.ErrExist) {
		t.Fatal("would overwrite", err)
	}
	if _, err = backupDatabase(live, live); !errors.Is(err, os.ErrExist) {
		t.Fatal("would overwrite the live database", err)
	}
	if _, err = db.Exec("INSERT INTO agents(name,token_hash) VALUES('second',randomblob(32))"); err != nil {
		t.Fatal(err)
	}
	// Restore into a fresh directory with the key recovered independently.
	restored := filepath.Join(t.TempDir(), "restore.db")
	for source, out := range map[string]string{name: restored, live + ".notifications.key": restored + ".notifications.key"} {
		data, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(out, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	restoredService, err := api.Open(restored, "demo-password", false)
	if err != nil {
		t.Fatal(err)
	}
	defer restoredService.Close()
	check, err := sql.Open("sqlite", restored)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	var count int
	if err = check.QueryRow("SELECT count(*) FROM agents").Scan(&count); err != nil || count != 1 {
		t.Fatal("inconsistent copy", count, err)
	}
	missing := filepath.Join(folder, "missing")
	if _, err = backupDatabase(missing, dest); err == nil {
		t.Fatal("created missing source")
	}
	if _, err = os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("missing source created")
	}
}

func TestDailySnapshotRotation(t *testing.T) {
	live := filepath.Join(t.TempDir(), "live.db")
	server, err := api.Open(live, "demo-password", false)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manual, err := backupDatabase(live, dir)
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for range 3 {
		last, err = dailyBackup(live, dir, 2)
		if err != nil {
			t.Fatal(err)
		}
	}
	report := snapshot.Inspect(dir, time.Now())
	if report.State != "verified" || len(report.Copies) != 2 || report.Copies[0].Size == 0 || report.Copies[0].Name != filepath.Base(last) {
		t.Fatal(report)
	}
	if snapshot.Inspect(dir, time.Now().Add(37*time.Hour)).State != "stale" {
		t.Fatal("stale")
	}
	if _, err = dailyBackup(filepath.Join(dir, "missing"), dir, 1); err == nil {
		t.Fatal("missing source")
	}
	report = snapshot.Inspect(dir, time.Now())
	if report.State != "failed" || len(report.Copies) != 2 {
		t.Fatal(report)
	}
	if _, err = os.Stat(manual); err != nil {
		t.Fatal(err)
	}
	if _, err = dailyBackup(live, filepath.Dir(live), 1); err == nil {
		t.Fatal("live directory accepted")
	}
}
