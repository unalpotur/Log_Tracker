package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"logscope/internal/snapshot"
	"net/http"
	"os"
	"slices"
	"time"
)

const (
	day          = 24 * hour
	cleanupLimit = 2000
	cleanupBytes = 16 << 20
)

type retentionPolicy struct {
	Version   int64 `json:"version"`
	Days      int   `json:"days"`
	Automatic bool  `json:"automatic"`
}

type archiveInfo struct {
	Backups     *snapshot.Report `json:"backups,omitempty"`
	History     historyPolicy    `json:"history"`
	Retired     []retiredAgent   `json:"retired"`
	Storage     *storageInfo     `json:"storage,omitempty"`
	Masking     masking          `json:"masking"`
	Retention   retentionPolicy  `json:"retention"`
	Total       int64            `json:"total"`
	Oldest      int64            `json:"oldest"`
	LastCleanup int64            `json:"lastCleanup"`
	LastCount   int64            `json:"lastCount"`
	LastAuto    bool             `json:"lastAuto"`
}

func loadRetention(tx *sql.Tx) (retentionPolicy, error) {
	var p retentionPolicy
	err := tx.QueryRow("SELECT retention_version,days,automatic FROM archive_settings WHERE id=1").Scan(&p.Version, &p.Days, &p.Automatic)
	return p, err
}

func (s *Server) protection(w http.ResponseWriter, r *http.Request) {
	tx, err := s.readers.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	var info archiveInfo
	info.History, err = loadHistory(tx)
	if failed(w, err) {
		return
	}
	info.Retired, err = loadRetired(tx)
	if failed(w, err) {
		return
	}
	info.Storage = storage(tx)
	info.Masking, err = loadMask(tx)
	if failed(w, err) {
		return
	}
	info.Retention, err = loadRetention(tx)
	if failed(w, err) {
		return
	}
	err = tx.QueryRow(`SELECT (SELECT count(*) FROM logs),(SELECT coalesce(min(time),0) FROM logs),
 last_cleanup,last_count,last_auto FROM archive_settings WHERE id=1`).
		Scan(&info.Total, &info.Oldest, &info.LastCleanup, &info.LastCount, &info.LastAuto)
	if !failed(w, err) && !failed(w, tx.Commit()) {
		info.Backups = snapshot.Inspect(os.Getenv("LOGSCOPE_BACKUP_DIR"), time.Now())
		respond(w, info)
	}
}

type cleanupPreview struct {
	Days      int    `json:"days"`
	Version   int64  `json:"version"`
	Cutoff    int64  `json:"cutoff"`
	Eligible  int64  `json:"eligible"`
	Protected int64  `json:"protected"`
	Count     int    `json:"count"`
	Bytes     int64  `json:"bytes"`
	Ticket    string `json:"ticket,omitempty"`
	Expires   int64  `json:"expires"`
	ids       []int64
}

// A stalled agent can still retry partial batches starting at its cursor.
// Keep those rows and the tail required by the next sliding window, even
// when the source has not sent a heartbeat in longer than the retention.
const oldLogs = ` FROM logs l JOIN sources s ON s.id=l.source_id
 LEFT JOIN source_policies p ON p.source_id=s.id WHERE l.time<?`
const canRemove = `(s.tracked=0 OR l.time<s.cursor-CASE WHEN p.threshold>1 THEN p.window_min*60000 ELSE 0 END)`

// Cap both the number of rows and the message volume per write transaction.
// The time index provides deterministic order even at identical timestamps.
func cleanupBatch(tx *sql.Tx, cutoff int64) ([]int64, int64, error) {
	rows, err := tx.Query(`SELECT l.id,octet_length(l.message)`+oldLogs+` AND `+canRemove+
		` ORDER BY l.time,l.level,l.id LIMIT ?`, cutoff, cleanupLimit)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var ids []int64
	var size int64
	for rows.Next() {
		var id, n int64
		if err = rows.Scan(&id, &n); err != nil {
			return nil, 0, err
		}
		if len(ids) > 0 && size+n > cleanupBytes {
			break
		}
		ids = append(ids, id)
		size += n
	}
	return ids, size, rows.Err()
}

func (s *Server) previewCleanup(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	var input struct {
		Days int `json:"days"`
	}
	if !parse(w, r, &input) {
		return
	}
	if input.Days < 1 || input.Days > 3650 {
		fail(w, 400, "Saklama süresi 1 ile 3650 gün arasında olmalı.")
		return
	}
	tx, err := s.readers.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	p, err := loadRetention(tx)
	if failed(w, err) {
		return
	}
	v := cleanupPreview{Days: input.Days, Version: p.Version, Cutoff: now() - int64(input.Days)*day}
	err = tx.QueryRow("SELECT count(*) FILTER (WHERE "+canRemove+"),count(*) FILTER (WHERE NOT "+canRemove+")"+oldLogs, v.Cutoff).
		Scan(&v.Eligible, &v.Protected)
	if failed(w, err) {
		return
	}
	v.ids, v.Bytes, err = cleanupBatch(tx, v.Cutoff)
	if failed(w, err) || failed(w, tx.Commit()) {
		return
	}
	v.Count = len(v.ids)
	if !s.demo {
		v.Ticket = secret()
		v.Expires = now() + 5*minute
		session, _ := r.Cookie("logscope")
		s.mu.Lock()
		for key, old := range s.previews {
			if old.Expires <= now() {
				delete(s.previews, key)
			}
		}
		s.previews[session.Value] = v
		s.mu.Unlock()
	}
	respond(w, v)
}

// Only the last preview in this authenticated session is valid. A confirmation
// consumes it even if the transaction subsequently detects a changed set.
func (s *Server) takePreview(session, ticket string) (cleanupPreview, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.previews[session]
	if !ok || v.Ticket != ticket || now() >= v.Expires {
		return cleanupPreview{}, false
	}
	delete(s.previews, session)
	return v, true
}

// PUT chooses a policy; POST removes exactly one confirmed batch. Never
// accept a client-provided SQL filter, list of IDs or absolute boundary.
func (s *Server) retention(w http.ResponseWriter, r *http.Request) {
	if s.demo {
		fail(w, 403, "Demo yalnızca önizlemeye izin verir.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	var input struct {
		Version   int64  `json:"version"`
		Days      int    `json:"days"`
		Automatic *bool  `json:"automatic"`
		Ticket    string `json:"ticket"`
		Confirm   bool   `json:"confirm"`
	}
	if !parse(w, r, &input) {
		return
	}
	manual := r.Method == "POST"
	if input.Version < 1 || input.Days < 1 || input.Days > 3650 ||
		(manual && input.Automatic != nil) || (!manual && input.Automatic == nil) {
		fail(w, 400, "Saklama süresini ve işlem türünü kontrol edin.")
		return
	}
	var v cleanupPreview
	if manual || *input.Automatic {
		if !input.Confirm || input.Ticket == "" {
			fail(w, 400, "Önizleme ve açık onay gerekli.")
			return
		}
		session, _ := r.Cookie("logscope")
		var ok bool
		v, ok = s.takePreview(session.Value, input.Ticket)
		if !ok || v.Days != input.Days || v.Version != input.Version {
			fail(w, 409, "Önizleme artık geçerli değil. Yeniden önizleyin.")
			return
		}
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	p, err := loadRetention(tx)
	if failed(w, err) {
		return
	}
	if p.Version != input.Version {
		fail(w, 409, "Saklama ayarları değişti. Sayfayı yenileyin.")
		return
	}
	if manual {
		ids, _, err := cleanupBatch(tx, v.Cutoff)
		if failed(w, err) {
			return
		}
		if len(ids) == 0 || !slices.Equal(ids, v.ids) {
			fail(w, 409, "Silinecek kayıtlar değişti veya kayıt kalmadı. Yeniden önizleyin.")
			return
		}
		if failed(w, deleteBatch(tx, ids, false, now())) || failed(w, s.commitChange(tx, r, 0, "Log arşivi", fmt.Sprintf("%d kayıt silindi", len(ids)))) {
			return
		}
		s.wakeStreams()
		respond(w, object{"deleted": len(ids)})
		return
	}
	p.Version++
	p.Days = input.Days
	p.Automatic = *input.Automatic
	_, err = tx.Exec("UPDATE archive_settings SET retention_version=?,days=?,automatic=? WHERE id=1", p.Version, p.Days, p.Automatic)
	if !failed(w, err) && !failed(w, s.commitChange(tx, r, 0, "Log arşivi", fmt.Sprintf("%d gün · Otomatik temizlik %s", p.Days, onOff(p.Automatic)))) {
		respond(w, p)
	}
}

func deleteBatch(tx *sql.Tx, ids []int64, automatic bool, at int64) error {
	data, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	result, err := tx.Exec("DELETE FROM logs WHERE id IN (SELECT value FROM json_each(?))", string(data))
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != int64(len(ids)) || n == 0 {
		return errors.New("beklenmeyen arşiv kayıt sayısı")
	}
	// SQLite may reuse the highest deleted INTEGER PRIMARY KEY. Preserve a
	// floor without rewriting older installations' logs to add AUTOINCREMENT.
	_, err = tx.Exec(`UPDATE archive_settings SET log_floor=max(log_floor,?),last_cleanup=?,last_count=?,last_auto=? WHERE id=1`,
		slices.Max(ids), at, n, automatic)
	return err
}

func (s *Server) cleanupExpired(ctx context.Context, at int64) error {
	if s.demo {
		return nil
	}
	if err := s.expireHistory(ctx, at); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		more, err := s.expiredBatch(ctx, at)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

// Select the bounded candidate set on a reader, then recheck the policy
// and protected time window under the writer lock for each short commit.
// This lets ingest run between chunks even when a backlog spans many days.
func (s *Server) expiredBatch(ctx context.Context, at int64) (bool, error) {
	tx, err := s.readers.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	p, err := loadRetention(tx)
	if err != nil || !p.Automatic {
		return false, err
	}
	cutoff := at - int64(p.Days)*day
	ids, _, err := cleanupBatch(tx, cutoff)
	if err != nil || len(ids) == 0 {
		return false, err
	}
	if err = tx.Commit(); err != nil {
		return false, err
	}
	for chunk := range slices.Chunk(ids, 500) {
		changed, err := s.expireChunk(ctx, p, cutoff, at, chunk)
		if !changed || err != nil {
			return false, err
		}
		s.wakeStreams()
	}
	return true, nil
}

func (s *Server) expireChunk(ctx context.Context, policy retentionPolicy, cutoff, at int64, ids []int64) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	current, err := loadRetention(tx)
	if err != nil || !current.Automatic || current != policy {
		return false, err
	}
	encoded, err := json.Marshal(ids)
	if err != nil {
		return false, err
	}
	var eligible int
	err = tx.QueryRowContext(ctx, "SELECT count(*)"+oldLogs+" AND l.id IN (SELECT value FROM json_each(?)) AND "+canRemove, cutoff, string(encoded)).Scan(&eligible)
	if err != nil || eligible != len(ids) {
		return false, err
	}
	if err = deleteBatch(tx, ids, true, at); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
func (s *Server) RunRetention(ctx context.Context) {
	if s.demo {
		return
	}
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-ticker.C:
			if err := s.cleanupExpired(ctx, t.UnixMilli()); err != nil && ctx.Err() == nil {
				log.Printf("Log arşivi temizlenemedi: %v", err)
			}
		}
	}
}
