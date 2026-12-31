package collector

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
)

func queueClient(t *testing.T, server, credential string) *Client {
	t.Helper()
	c, err := New(server, strings.Repeat(credential, 43), Local{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Error(err)
		}
	})
	return c
}

func TestDiskQueueProtection(t *testing.T) {
	const server = "https://center"
	dir := filepath.Join(t.TempDir(), "spool")
	c := queueClient(t, server, "a")
	if err := c.EnableQueue(dir, 8<<20); err != nil {
		t.Fatal(err)
	}
	if queueClient(t, server, "a").EnableQueue(dir, 8<<20) == nil {
		t.Fatal("shared lock")
	}
	w := model.Watch{ID: 4, Kind: "service", Key: "test.service", Since: 22, From: 22}
	if err := c.queue.reconcile([]model.Watch{w}); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if queueClient(t, "https://another", "a").EnableQueue(dir, 8<<20) == nil {
		t.Fatal("foreign center")
	}
	other := queueClient(t, server, "b")
	if err := other.EnableQueue(dir, 8<<20); err != nil {
		t.Fatal(err)
	}
	if ws, err := other.queue.cached(); err != nil || len(ws) != 0 {
		t.Fatal("different credential inherited cached authorization", ws, err)
	}
	if err := other.queue.reconcile([]model.Watch{w}); err != nil {
		t.Fatal(err)
	}
	if ws, err := other.queue.cached(); err != nil || len(ws) != 1 {
		t.Fatal("authorized rotation failed", ws, err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(dir, "queue.key")
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if c.EnableQueue(dir, 8<<20) == nil {
		t.Fatal("unexpected key accepted")
	}
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if c.EnableQueue(dir, 8<<20) == nil {
		t.Fatal("missing key replaced")
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if c.EnableQueue(dir, 8<<20) == nil {
		t.Fatal("public directory accepted")
	}
}

func TestDiskQueueCapacityAndPartialWindow(t *testing.T) {
	c := queueClient(t, "https://center", "a")
	if err := c.EnableQueue(filepath.Join(t.TempDir(), "spool"), 8<<20); err != nil {
		t.Fatal(err)
	}
	q := c.queue
	w := model.Watch{ID: 1, Kind: "service", Key: "test.service", Since: 100, From: 100}
	if err := q.reconcile([]model.Watch{w}); err != nil {
		t.Fatal(err)
	}
	b := model.Batch{SourceID: 1, Since: 100, From: 100, To: 200, Partial: true, Events: []model.Event{{UID: "first", At: 100, Message: strings.Repeat("a", 3<<20)}}}
	for i := 0; i < 2; i++ {
		if err := q.put(b, "not-final"); err != nil {
			t.Fatal(err)
		}
		b.Events[0].UID = "next"
	}
	b.Partial = false
	if err := q.put(b, "last"); !errors.Is(err, errQueueFull) {
		t.Fatal(err)
	}
	report, err := q.report()
	if err != nil || !report.Full || report.Events != 2 || report.Bytes >= report.Limit {
		t.Fatal(report, err)
	}
	if ws, err := q.cached(); err != nil || len(ws) != 1 || ws[0] != w {
		t.Fatal("skipped a partial window", ws, err)
	}
	for i, uid := range []string{"first", "next"} {
		seq, packet, err := q.head(w)
		if err != nil || packet.Events[0].UID != uid {
			t.Fatal("wrong order", i, err)
		}
		if err = q.ack(seq, packet); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.put(b, "last"); err != nil {
		t.Fatal(err)
	}
	if r, err := q.report(); err != nil || r.Full || r.Events != 1 {
		t.Fatal(r, err)
	}
	if ws, err := q.cached(); err != nil || len(ws) != 1 || ws[0].From != 200 || ws[0].JournalCursor != "last" {
		t.Fatal("cursor not committed", ws, err)
	}
	if _, err := q.db.Exec("UPDATE blocks SET data=zeroblob(length(data))"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := q.head(w); err == nil {
		t.Fatal("corrupted block accepted")
	}
	if report, err = q.report(); err != nil || report.Batches != 1 {
		t.Fatal("deleted unacknowledged data", err)
	}
}

func TestJournalCursorAndRotation(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$2" in
 --cursor=present)
   echo '{"__CURSOR":"present","__REALTIME_TIMESTAMP":"99000","MESSAGE":"old"}' ;;
 --cursor=vacuumed)
   echo '{"__CURSOR":"nearest","__REALTIME_TIMESTAMP":"101000","MESSAGE":"later"}'
   exit 0 ;;
 --cursor=invalid) exit 1 ;;
 --since=@0.100) ;;
 *) exit 2 ;;
esac
echo '{"__CURSOR":"one","__REALTIME_TIMESTAMP":"100000","MESSAGE":"a"}'
echo '{"__CURSOR":"two","__REALTIME_TIMESTAMP":"100010","MESSAGE":"b"}'`
	if err := os.WriteFile(filepath.Join(dir, "journalctl"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	for _, cursor := range []string{"present", "vacuumed", "invalid"} {
		w := model.Watch{Kind: "service", Key: "sample.service", From: 100, JournalCursor: cursor}
		var ids []string
		err := (Local{}).Read(t.Context(), w, 200, func(e model.Event) error { ids = append(ids, e.UID); return nil })
		if err != nil || strings.Join(ids, ",") != "one,two" {
			t.Errorf("%s: %v %v", cursor, ids, err)
		}
	}
}
