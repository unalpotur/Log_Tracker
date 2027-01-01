package collector

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"logscope/internal/model"
)

func TestFileWatchRotationAndResume(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "worker.log")
	write := func(text string, truncate bool) {
		t.Helper()
		flags := os.O_CREATE | os.O_APPEND | os.O_WRONLY
		if truncate {
			flags |= os.O_TRUNC
		}
		f, err := os.OpenFile(path, flags, 0600)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString(text); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	write("before\nold", false)
	w := model.Watch{ID: 1, Kind: "file", Key: path, From: 50, Since: 50}
	collect := func(want ...string) {
		t.Helper()
		r := &fileWindow{}
		var got []string
		err := r.Read(t.Context(), w, w.From+100, func(e model.Event) error { got = append(got, e.Message); return nil })
		if err != nil || !slices.Equal(want, got) {
			t.Fatalf("%q, %v", got, err)
		}
		w.FilePosition = r.next
		w.From += 100
	}
	collect()
	write("old\nfirst\r\nmissing", false)
	collect("first")
	collect()
	write(" part\n", false)
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	write("replacement\n", false)
	collect("missing part")
	collect("replacement")
	write("longer after truncate\n", true)
	collect("longer after truncate")
	collect()
	write("ok\n", true)
	collect("ok")
	client := queueClient(t, "https://center", "a")
	raw, _ := json.Marshal([]string{path})
	if err := client.AllowFiles(string(raw)); err != nil {
		t.Fatal(err)
	}
	if err := client.EnableQueue(filepath.Join(dir, "queue"), 8<<20); err != nil {
		t.Fatal(err)
	}
	if err := client.queue.reconcile([]model.Watch{w}); err != nil {
		t.Fatal(err)
	}
	cached, err := client.queue.cached()
	if err != nil || len(cached) != 1 || cached[0].FilePosition != w.FilePosition {
		t.Fatal(cached, err)
	}
	write("ERROR offline\n", false)
	if err = client.collect(context.Background(), cached[0], w.From+10, false); err != nil {
		t.Fatal(err)
	}
	_, b, err := client.queue.head(w)
	if err != nil || len(b.Events) != 1 || b.Events[0].Message != "ERROR offline" || b.FilePosition == w.FilePosition {
		t.Fatal(b, err)
	}
	again, err := client.queue.cached()
	if err != nil || again[0].FilePosition != b.FilePosition {
		t.Fatal("offline checkpoint", err)
	}
}
func TestFileWatchIsLocalOnly(t *testing.T) {
	c := &Client{}
	for _, value := range []string{`["../main.log"]`, `["/etc/shadow"]`, `["/var/log/*.log"]`, `["/app.log","/app.log"]`} {
		if c.AllowFiles(value) == nil {
			t.Fatal(value)
		}
	}
	key := filepath.Join(t.TempDir(), "test.log")
	if err := os.Symlink("/dev/null", key); err != nil {
		t.Fatal(err)
	}
	if f, _, err := openLog(key); err == nil {
		f.Close()
		t.Fatal("symlink opened")
	}
	if err := c.collect(t.Context(), model.Watch{Kind: "file", Key: "/tmp/not-listed.log"}, 20, false); err == nil {
		t.Fatal("unauthorized path")
	}
}
