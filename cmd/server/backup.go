package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"modernc.org/sqlite"
)

func fileURI(path string) string {
	return (&url.URL{Scheme: "file", Path: path}).String()
}

// Publish only a complete, consistent snapshot. Never open the destination
// provided by the user for writing or copy the separate credentials file.
func backupDatabase(src, dst string) (string, error) {
	if src == ":memory:" || src == "" || dst == "" {
		return "", errors.New("dosya tabanlı kaynak ve hedef gerekli")
	}
	path, err := filepath.Abs(src)
	if err != nil {
		return "", err
	}
	dst, err = filepath.Abs(dst)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(dst); err == nil {
		if !info.IsDir() {
			return "", os.ErrExist
		}
		dst = filepath.Join(dst, time.Now().UTC().Format("logscope-20060102T150405.000000000Z.db"))
	} else if !os.IsNotExist(err) {
		return "", err
	}
	dir := filepath.Dir(dst)
	work, err := os.MkdirTemp(dir, ".logscope-snapshot-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	temp := filepath.Join(work, "verified.db")
	database, err := sql.Open("sqlite", fileURI(path)+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return "", err
	}
	defer database.Close()
	conn, err := database.Conn(context.Background())
	if err != nil {
		return "", err
	}
	defer conn.Close()
	err = conn.Raw(func(driver any) error {
		db, ok := driver.(interface {
			NewBackup(string) (*sqlite.Backup, error)
		})
		if !ok {
			return errors.New("SQLite yedekleme desteği gerekli")
		}
		b, err := db.NewBackup(fileURI(temp))
		if err != nil {
			return err
		}
		_, err = b.Step(-1)
		return errors.Join(err, b.Finish())
	})
	if err != nil {
		return "", err
	}
	if err = os.Chmod(temp, 0600); err != nil {
		return "", err
	}
	if err = verifySnapshot(temp); err != nil {
		return "", err
	}
	if err = os.Link(temp, dst); err != nil {
		return "", err
	}
	handle, err := os.Open(dir)
	if err != nil {
		return "", err
	}
	defer handle.Close()
	return dst, handle.Sync()
}

func verifySnapshot(path string) error {
	// Ignore all sidecars, exactly as on a clean restore host.
	copy, err := sql.Open("sqlite", fileURI(path)+"?mode=ro&immutable=1")
	if err != nil {
		return err
	}
	defer copy.Close()
	var status string
	if err = copy.QueryRow("PRAGMA integrity_check").Scan(&status); err != nil {
		return err
	}
	if status != "ok" {
		return errors.New("SQLite yedek bütünlüğü doğrulanamadı")
	}
	var invalid bool
	if err = copy.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_foreign_key_check)").Scan(&invalid); err != nil {
		return err
	}
	if invalid {
		return errors.New("yedekte geçersiz kayıt bağlantısı var")
	}
	var count int
	if err = copy.QueryRow("SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('agents','sources','logs','alarms','archive_settings')").Scan(&count); err != nil {
		return err
	}
	if count != 5 {
		return fmt.Errorf("Logscope tablosu eksik (%d/5)", count)
	}
	return nil
}
