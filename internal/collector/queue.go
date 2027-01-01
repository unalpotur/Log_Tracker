package collector

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"logscope/internal/model"
	_ "modernc.org/sqlite"
)

// The database never receives plaintext events. The directory lock also
// excludes a second process issuing requests for the same local cursor.
type diskQueue struct {
	dir        *os.File
	db         *sql.DB
	cipher     cipher.AEAD
	limit      int64
	credential [32]byte
}

var errQueueFull = errors.New("yerel log kuyruğu dolu, aktarım bekleniyor")

const queueSchema = `
PRAGMA foreign_keys=ON;
PRAGMA journal_mode=DELETE;
PRAGMA synchronous=FULL;
CREATE TABLE IF NOT EXISTS state(
 id INTEGER PRIMARY KEY CHECK(id=1), origin TEXT NOT NULL, key_id BLOB NOT NULL,
 credential BLOB, bytes INTEGER DEFAULT 0, events INTEGER DEFAULT 0,
 batches INTEGER DEFAULT 0, full INTEGER DEFAULT 0
);
CREATE TABLE IF NOT EXISTS watches(
 id INTEGER PRIMARY KEY, kind TEXT NOT NULL, key TEXT NOT NULL, since INTEGER NOT NULL,
 ack INTEGER NOT NULL, next INTEGER NOT NULL, journal TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS multiline(
 source INTEGER PRIMARY KEY REFERENCES watches(id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS blocks(
 seq INTEGER PRIMARY KEY, source INTEGER NOT NULL REFERENCES watches(id) ON DELETE CASCADE,
 start INTEGER NOT NULL, partial INTEGER NOT NULL, events INTEGER NOT NULL,
 created INTEGER NOT NULL, data BLOB NOT NULL
);
CREATE TABLE IF NOT EXISTS retries(
 seq INTEGER PRIMARY KEY REFERENCES blocks(seq) ON DELETE CASCADE, idx INTEGER NOT NULL, attempts INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS rejected(
 id INTEGER PRIMARY KEY, source INTEGER NOT NULL, created INTEGER NOT NULL, data BLOB NOT NULL
);
CREATE INDEX IF NOT EXISTS blocks_by_source ON blocks(source,seq);
CREATE TRIGGER IF NOT EXISTS added AFTER INSERT ON blocks BEGIN
 UPDATE state SET bytes=bytes+length(new.data),events=events+new.events,batches=batches+1;
END;
CREATE TRIGGER IF NOT EXISTS removed AFTER DELETE ON blocks BEGIN
 UPDATE state SET bytes=bytes-length(old.data),events=events-old.events,batches=batches-1,full=0;
END;`

func (c *Client) EnableQueue(path string, limit int64) error {
	if c.queue != nil || !filepath.IsAbs(path) || limit < 8<<20 || limit > 4096<<20 {
		return errors.New("kuyruk için mutlak dizin ve 8–4096 MiB sınır gerekli")
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("kuyruk dizini ajana ait ve 0700 olmalı")
	}
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	q := &diskQueue{dir: dir, limit: limit, credential: sha256.Sum256([]byte(c.token))}
	defer func() {
		if c.queue == nil {
			q.close()
		}
	}()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("kuyruk kilitlenemedi: %w", err)
	}
	dbPath := filepath.Join(path, "queue.db")
	keyPath := filepath.Join(path, "queue.key")
	for _, name := range []string{dbPath, keyPath} {
		st, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !st.Mode().IsRegular() || st.Mode().Perm() != 0600 {
			return errors.New("kuyruk dosyaları normal dosya ve 0600 olmalı")
		}
	}
	key, err := os.ReadFile(keyPath)
	if errors.Is(err, os.ErrNotExist) {
		if _, e := os.Stat(dbPath); !errors.Is(e, os.ErrNotExist) {
			return errors.New("mevcut kuyruğun anahtarı bulunamadı")
		}
		key = make([]byte, 32)
		rand.Read(key)
		f, err := os.OpenFile(keyPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = f.Write(key)
		if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
			return err
		}
		if err = dir.Sync(); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if len(key) != 32 {
		return errors.New("kuyruk anahtarı geçersiz")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	q.cipher, err = cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(dbPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	uri := url.URL{Scheme: "file", Path: dbPath}
	q.db, err = sql.Open("sqlite", uri.String()+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return err
	}
	q.db.SetMaxOpenConns(1)
	if _, err = q.db.Exec(queueSchema); err != nil {
		return err
	}
	fingerprint := sha256.Sum256(key)
	if _, err = q.db.Exec("INSERT OR IGNORE INTO state(id,origin,key_id) VALUES(1,?,?)", c.server, fingerprint[:]); err != nil {
		return err
	}
	var origin string
	var saved []byte
	if err = q.db.QueryRow("SELECT origin,key_id FROM state").Scan(&origin, &saved); err != nil {
		return err
	}
	if origin != c.server || subtle.ConstantTimeCompare(saved, fingerprint[:]) != 1 {
		return errors.New("merkez veya yerel anahtar mevcut kuyrukla eşleşmiyor")
	}
	c.queue = q
	return nil
}

func (q *diskQueue) close() error {
	var err error
	if q.db != nil {
		err = q.db.Close()
	}
	return errors.Join(err, q.dir.Close())
}

func (c *Client) Close() error {
	if c.queue == nil {
		return nil
	}
	err := c.queue.close()
	c.queue = nil
	return err
}

func (q *diskQueue) report() (*model.QueueReport, error) {
	r := &model.QueueReport{Limit: q.limit}
	err := q.db.QueryRow(`SELECT bytes,events,batches,full,coalesce((SELECT created FROM blocks ORDER BY seq LIMIT 1),0) FROM state`).Scan(&r.Bytes, &r.Events, &r.Batches, &r.Full, &r.Oldest)
	if err != nil {
		return nil, err
	}
	if err = q.db.QueryRow("SELECT count(*),coalesce((SELECT source FROM rejected ORDER BY id DESC LIMIT 1),0) FROM rejected").Scan(&r.Rejected, &r.RejectedSource); err != nil {
		return nil, err
	}
	r.Full = r.Full || r.Bytes >= q.limit
	if r.Batches == 0 {
		return r, nil
	}
	rows, err := q.db.Query("SELECT id FROM watches WHERE kind='docker' AND EXISTS(SELECT 1 FROM blocks WHERE source=watches.id)")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		r.PendingDocker = append(r.PendingDocker, id)
	}
	return r, rows.Err()
}

func (q *diskQueue) deny() error {
	_, err := q.db.Exec("UPDATE state SET credential=NULL")
	return err
}

// Only a successful authenticated inventory can replace the watch list.
// next is the end of the last completely read window. ack is the server
// cursor. A lost reply can advance ack without requiring another upload.
func (q *diskQueue) reconcile(remote []model.Watch) error {
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT id,kind,key,since,ack,next FROM watches")
	if err != nil {
		return err
	}
	type previous struct {
		model.Watch
		ack int64
	}
	prev := make(map[int64]previous)
	for rows.Next() {
		var p previous
		if err = rows.Scan(&p.ID, &p.Kind, &p.Key, &p.Since, &p.ack, &p.From); err != nil {
			rows.Close()
			return err
		}
		prev[p.ID] = p
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, w := range remote {
		if w.ID <= 0 || w.Since <= 0 || w.Since > w.From || w.Key == "" || (w.Kind != "docker" && w.Kind != "service" && w.Kind != "file" && w.Kind != model.Kubernetes) {
			return errors.New("merkez geçerli bir kuyruk takip bilgisi döndürmedi")
		}
		old, ok := prev[w.ID]
		delete(prev, w.ID)
		if ok && old.Kind == w.Kind && old.Key == w.Key && old.Since == w.Since && old.ack <= w.From && old.From >= w.From {
			if old.ack != w.From {
				if _, err = tx.Exec("DELETE FROM blocks WHERE source=? AND start<?", w.ID, w.From); err != nil {
					return err
				}
				if _, err = tx.Exec("UPDATE watches SET ack=? WHERE id=?", w.From, w.ID); err != nil {
					return err
				}
			}
			continue
		}
		if _, err = tx.Exec("DELETE FROM watches WHERE id=?", w.ID); err != nil {
			return err
		}
		if _, err = tx.Exec("INSERT INTO watches(id,kind,key,since,ack,next,journal) VALUES(?,?,?,?,?,?,?)", w.ID, w.Kind, w.Key, w.Since, w.From, w.From, w.FilePosition); err != nil {
			return err
		}
	}
	// Cache the option as well as the cursor for offline collection.
	if _, err = tx.Exec("DELETE FROM multiline"); err != nil {
		return err
	}
	for _, w := range remote {
		if w.Multiline {
			if _, err = tx.Exec("INSERT INTO multiline(source) VALUES(?)", w.ID); err != nil {
				return err
			}
		}
	}
	for id := range prev {
		if _, err = tx.Exec("DELETE FROM watches WHERE id=?", id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec("UPDATE state SET credential=? WHERE credential IS NOT ?", q.credential[:], q.credential[:]); err != nil {
		return err
	}
	return tx.Commit()
}

func (q *diskQueue) cached() ([]model.Watch, error) {
	rows, err := q.db.Query(`SELECT id,kind,key,since,next,journal,EXISTS(SELECT 1 FROM multiline WHERE source=watches.id) FROM watches
        WHERE (SELECT credential FROM state)=? ORDER BY id`, q.credential[:])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var watches []model.Watch
	for rows.Next() {
		var w model.Watch
		if err = rows.Scan(&w.ID, &w.Kind, &w.Key, &w.Since, &w.From, &w.JournalCursor, &w.Multiline); err != nil {
			return nil, err
		}
		if w.Kind == "file" {
			w.FilePosition = w.JournalCursor
			w.JournalCursor = ""
		}
		watches = append(watches, w)
	}
	return watches, rows.Err()
}

func (q *diskQueue) tail(id int64) (pending, partial bool, err error) {
	err = q.db.QueryRow("SELECT partial FROM blocks WHERE source=? ORDER BY seq DESC LIMIT 1", id).Scan(&partial)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return true, partial, err
}

func (q *diskQueue) put(b model.Batch, journal string) error {
	payload, err := json.Marshal(b)
	if err != nil {
		return err
	}
	if len(payload) > 8<<20 {
		return errors.New("8 MiB paket sınırı aşıldı")
	}
	data := q.cipher.Seal(nil, nil, payload, nil)
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var used int64
	if err = tx.QueryRow("SELECT bytes FROM state").Scan(&used); err != nil {
		return err
	}
	if used+int64(len(data)) > q.limit {
		if _, err = tx.Exec("UPDATE state SET full=1"); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return errQueueFull
	}
	if _, err = tx.Exec("INSERT INTO blocks(source,start,partial,events,created,data) VALUES(?,?,?,?,?,?)", b.SourceID, b.From, b.Partial, len(b.Events), time.Now().UnixMilli(), data); err != nil {
		return err
	}
	if !b.Partial {
		if _, err = tx.Exec("UPDATE watches SET next=?,journal=? WHERE id=?", b.To, journal, b.SourceID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (q *diskQueue) head(w model.Watch) (int64, model.Batch, error) {
	var b model.Batch
	var seq, start int64
	var data []byte
	err := q.db.QueryRow("SELECT seq,start,data FROM blocks WHERE source=? ORDER BY seq LIMIT 1", w.ID).Scan(&seq, &start, &data)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, b, nil
	}
	if err != nil {
		return 0, b, err
	}
	raw, err := q.cipher.Open(nil, nil, data, nil)
	if err != nil || json.Unmarshal(raw, &b) != nil || b.SourceID != w.ID || b.Since != w.Since || b.From != start || w.Kind == "docker" && b.DockerKey != w.Key {
		return 0, b, errors.New("yerel kuyruk paketi doğrulanamadı")
	}
	return seq, b, nil
}

func (q *diskQueue) ack(seq int64, b model.Batch) error {
	tx, err := q.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("DELETE FROM blocks WHERE seq=? AND source=?", seq, b.SourceID); err != nil {
		return err
	}
	if !b.Partial {
		if _, err = tx.Exec("UPDATE watches SET ack=? WHERE id=?", b.To, b.SourceID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Bound replay work per source. Network I/O never holds the database lock.
func (c *Client) drain(ctx context.Context, w model.Watch) error {
	for i := 0; i < 64; i++ {
		seq, b, err := c.queue.head(w)
		if err != nil || seq == 0 {
			return err
		}
		if err = c.post(ctx, "batch", b, nil); err != nil {
			var status responseError
			if eventRejected(err) && errors.As(err, &status) && status.index < len(b.Events) {
				separated, e := c.queue.reject(seq, b, status.index)
				if e != nil {
					return e
				}
				if separated {
					continue
				}
			}
			return err
		}
		if err = c.queue.ack(seq, b); err != nil {
			return err
		}
	}
	return nil
}

func eventRejected(err error) bool {
	var status responseError
	return errors.As(err, &status) && status.code == 400 && status.reason == "event" && status.index >= 0
}

// Only an explicit rejection of the same record can advance this counter.
// Move one encrypted event aside and retry the remaining batch, even if it
// is now empty. The center must still acknowledge the original window.
func (q *diskQueue) reject(seq int64, b model.Batch, index int) (bool, error) {
	tx, err := q.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var attempts int
	if err = tx.QueryRow(`INSERT INTO retries(seq,idx,attempts) VALUES(?,?,1)
 ON CONFLICT(seq) DO UPDATE SET idx=excluded.idx,attempts=CASE WHEN idx=excluded.idx THEN attempts+1 ELSE 1 END
 RETURNING attempts`, seq, index).Scan(&attempts); err != nil {
		return false, err
	}
	if attempts < 3 {
		return false, tx.Commit()
	}
	rejected := b
	rejected.Events = []model.Event{b.Events[index]}
	raw, err := json.Marshal(rejected)
	if err != nil {
		return false, err
	}
	data := q.cipher.Seal(nil, nil, raw, nil)
	var used, count int64
	if err = tx.QueryRow("SELECT coalesce(sum(length(data)),0),count(*) FROM rejected").Scan(&used, &count); err != nil {
		return false, err
	}
	if used+int64(len(data)) > min(q.limit, 64<<20) || count >= 4096 {
		return false, errors.New("ayrılan kayıt alanı dolu, ajan kuyruğunu inceleyin")
	}
	if _, err = tx.Exec("INSERT INTO rejected(source,created,data) VALUES(?,?,?)", b.SourceID, time.Now().UnixMilli(), data); err != nil {
		return false, err
	}
	b.Events = append(b.Events[:index], b.Events[index+1:]...)
	raw, err = json.Marshal(b)
	if err != nil {
		return false, err
	}
	next := q.cipher.Seal(nil, nil, raw, nil)
	if _, err = tx.Exec("UPDATE state SET events=events-1,bytes=bytes+?-(SELECT length(data) FROM blocks WHERE seq=?),full=0", len(next), seq); err != nil {
		return false, err
	}
	if _, err = tx.Exec("UPDATE blocks SET data=?,events=events-1 WHERE seq=?", next, seq); err != nil {
		return false, err
	}
	if _, err = tx.Exec("DELETE FROM retries WHERE seq=?", seq); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
