package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
)

// ResetMFAOffline is a local maintenance operation. Opening the regular server
// would run migrations, touch jobs and load (or create) a notification key.
// Recovery must work without the lost key and must not do any of those things.
func ResetMFAOffline(path, username, confirmation string) error {
	if !usernamePattern.MatchString(username) || confirmation != username {
		return errors.New("Geçerli kullanıcı adını iki seçenekte de aynı şekilde yazın.")
	}
	file, err := filepath.Abs(path)
	if err != nil || path == "" || path == ":memory:" {
		return errors.New("Mevcut Logscope veritabanı dosyasını belirtin.")
	}
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0600 != 0600 {
		return errors.New("Veritabanı okunabilir ve yazılabilir bir dosya olmalı. Sembolik bağlantı kullanmayın.")
	}
	uid := os.Geteuid()
	if int(info.Sys().(*syscall.Stat_t).Uid) != uid {
		return errors.New("Komutu veritabanı dosyasının sahibi olarak çalıştırın.")
	}

	// BEGIN EXCLUSIVE alone does not exclude readers in WAL mode. Exclusive
	// locking mode must be selected before this connection first reads the DB.
	uri := url.URL{Scheme: "file", Path: file, RawQuery: "mode=rw&_pragma=locking_mode(EXCLUSIVE)&_txlock=exclusive"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return errors.New("Veritabanı açılamadı.")
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return errors.New("Veritabanı kilitlenemedi. Merkezi durdurun ve dosya izinlerini kontrol edin.")
	}
	defer tx.Rollback()
	id := owner.ID
	if username != owner.Username {
		err = tx.QueryRow("SELECT id FROM panel_users WHERE username=? COLLATE BINARY", username).Scan(&id)
		if err != nil || id <= 0 {
			return errors.New("Panel hesabı bulunamadı.")
		}
	}
	res, err := tx.Exec("DELETE FROM panel_mfa WHERE user_id=?", id)
	if err != nil {
		return errors.New("İki adımlı doğrulama kaydı silinemedi.")
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return errors.New("Bu hesapta iki adımlı doğrulama etkin değil.")
	}
	event := auditEvent{
		Username: fmt.Sprintf("yerel:uid=%d", uid), Action: "session.mfa", Outcome: "success",
		TargetID: id, Target: username, Detail: "İki adımlı doğrulama yerel konsoldan çevrimdışı sıfırlandı",
	}
	if _, err := event.insert(tx); err != nil {
		return errors.New("Denetim kaydı yazılamadığı için sıfırlama iptal edildi.")
	}
	if err := tx.Commit(); err != nil {
		return errors.New("İki adımlı doğrulama sıfırlaması kaydedilemedi.")
	}
	return nil
}
