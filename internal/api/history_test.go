package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"logscope/internal/model"
)

func TestArchiveReadPool(t *testing.T) {
	f := start(t, filepath.Join(t.TempDir(), "a + b.db"))
	at := now() - minute
	token := watchForTest(t, f, at)
	if f.s.readers == f.s.db || f.s.readers.Stats().MaxOpenConnections != 4 {
		t.Fatal("no independent pool")
	}
	if _, err := f.s.readers.Exec("DELETE FROM logs"); err == nil {
		t.Fatal("read connection writable")
	}
	rows, err := f.s.readers.Query("SELECT id FROM sources")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal(rows.Err())
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if _, err = f.s.db.ExecContext(ctx, "UPDATE sources SET name=name WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 1, Events: []model.Event{{UID: "test", At: at, Message: "ok"}}}, token, 200, nil)
	if f.n("SELECT count(*) FROM logs") != 1 {
		t.Fatal("blocked ingest")
	}
}

func TestAlarmPaginationAndAtomicResolution(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	token := watchForTest(t, f, at)
	b := model.Batch{SourceID: 1, From: at, To: at + 100}
	for i := range 103 {
		b.Events = append(b.Events, model.Event{At: at, UID: fmt.Sprint(i), Message: fmt.Sprintf("ERROR order %d", i)})
	}
	b.Events = append(b.Events, model.Event{At: at + 2, UID: "repeat", Message: "ERROR order 0"}, model.Event{At: at + 1, UID: "other", Message: "FATAL"})
	f.call("POST", "agent/batch", b, token, 200, nil)
	type page struct {
		More bool
		Rows []struct{ ID, Last int64 }
	}
	var first, second page
	f.call("GET", "alarms?level=error", nil, "", 200, &first)
	if len(first.Rows) != 100 || !first.More || first.Rows[0].ID != 1 || first.Rows[1].ID != 103 {
		t.Fatal("wrong order")
	}
	tail := first.Rows[99]
	f.call("GET", fmt.Sprintf("alarms?level=error&before=%d&beforeLast=%d", tail.ID, tail.Last), nil, "", 200, &second)
	if len(second.Rows) != 3 || second.More || second.Rows[2].ID != 2 {
		t.Fatal(second)
	}
	f.call("GET", "alarms?level=info", nil, "", 400, nil)
	f.call("POST", "alarms/resolve", object{"ids": []int{1, 1}}, "", 400, nil)
	f.call("POST", "alarms/resolve", object{"ids": []int{1, 999}}, "", 409, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NOT NULL") != 0 {
		t.Fatal("partial update")
	}
	f.call("POST", "alarms/resolve", object{"ids": []int{1, 3}}, "", 200, nil)
	if f.n("SELECT count(*) FROM alarms WHERE resolved IS NOT NULL") != 2 || f.n("SELECT count(*) FROM audit_events WHERE action='monitoring.resolve' AND detail='Toplu çözüm'") != 2 {
		t.Fatal("bulk resolution or audit missing")
	}
}

func TestCompressedBuildAssets(t *testing.T) {
	f := start(t, ":memory:")
	name := "assets/index-v4qWw57B.js"
	raw := []byte(strings.Repeat("let a=1;\n", 80))
	handler := f.s.Handler(fstest.MapFS{name: &fstest.MapFile{Data: raw}, "index.html": &fstest.MapFile{Data: raw}})
	for _, path := range []string{"/" + name, "/", "/api/v1/session", "/assets/missing-a1234567.js"} {
		for _, enc := range []string{"br, gzip", "gzip;q=0"} {
			req := httptest.NewRequest(http.MethodGet, "http://localhost"+path, nil)
			req.Header.Set("Accept-Encoding", enc)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if path != "/"+name {
				if rec.Header().Get("Cache-Control") != "no-store" {
					t.Fatal(path, rec.Header())
				}
				continue
			}
			if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
				t.Fatal(rec.Header())
			}
			if enc == "gzip;q=0" {
				if !bytes.Equal(rec.Body.Bytes(), raw) {
					t.Fatal("unexpected encoding")
				}
				continue
			}
			reader, err := gzip.NewReader(rec.Body)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := io.ReadAll(reader)
			reader.Close()
			if err != nil || !bytes.Equal(decoded, raw) {
				t.Fatal("compression")
			}
		}
	}
}
