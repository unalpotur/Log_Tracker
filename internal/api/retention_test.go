package api

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func (f *fixture) preview(days int) cleanupPreview {
	f.t.Helper()
	var v cleanupPreview
	f.call("POST", "protection/preview", object{"days": days}, "", 200, &v)
	if v.Ticket == "" || v.Days != days || v.Expires <= now() || v.Version < 1 {
		f.t.Fatal(v)
	}
	return v
}

func (v cleanupPreview) confirmation() object {
	return object{"version": v.Version, "days": v.Days, "confirm": true, "ticket": v.Ticket}
}

func TestManualCleanupAndHighWatermark(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	f := start(t, path)
	base := now() - 4*day
	key := watchForTest(t, f, base)
	f.call("PATCH", "sources/1", object{"rules": checkoutRules()}, "", 200, nil)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/notify"}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: base, To: base + 10, Events: []model.Event{
		{UID: "1", At: base, Message: "ERROR unavailable"},
		{UID: "2", At: base + 1, Message: "ERROR probe"},
	}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	if err := f.s.cleanupExpired(t.Context(), now()+100*day); err != nil {
		t.Fatal(err)
	}
	v := f.preview(2)
	if v.Eligible != 2 || v.Count != 2 || v.Protected != 0 || v.Bytes != int64(len("ERROR unavailableERROR probe")) || f.n("SELECT count(*) FROM logs") != 2 {
		t.Fatal(v)
	}
	// Even another expired event received after the preview is outside its scope.
	b.From = b.To
	b.To += 10
	b.Events = []model.Event{{UID: "3", At: b.From, Message: "late"}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	f.call("POST", "protection/cleanup", v.confirmation(), "", 409, nil)
	if f.n("SELECT count(*) FROM logs") != 3 {
		t.Fatal("stale selection deleted")
	}
	v = f.preview(2)
	var result struct{ Deleted int }
	f.call("POST", "protection/cleanup", v.confirmation(), "", 200, &result)
	f.call("POST", "protection/cleanup", v.confirmation(), "", 409, nil)
	if result.Deleted != 3 || f.n("SELECT count(*) FROM logs") != 0 || f.n("SELECT count(*) FROM log_exclusions") != 0 ||
		f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 1 || f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 1 ||
		f.n("SELECT count(*) FROM pragma_foreign_key_check") != 0 || f.n("SELECT cursor FROM sources") != int(b.To) {
		t.Fatal("cleanup affected unrelated state")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	var info archiveInfo
	f.call("GET", "protection", nil, "", 200, &info)
	if info.LastCleanup < base || info.LastCount != 3 || info.LastAuto || info.Retention.Automatic || info.Total != 0 {
		t.Fatal(info)
	}
	b.From = b.To
	b.To += 10
	b.Events = []model.Event{{UID: "4", At: b.From, Message: "received after cleanup"}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	rows := nextFrame(t, f.openStream("?after=3", ""), 4, 1, false, false)
	if rows[0].ID != 4 {
		t.Fatal("reused deleted ID")
	}
}

func TestCleanupPreservesPartialBatchesAndWindows(t *testing.T) {
	f := start(t, ":memory:")
	base := now() - 3*day
	key := watchForTest(t, f, base)
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 2, Window: 5}}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: base, To: base + 6*minute, Events: []model.Event{
		{UID: "old", At: base, Message: "info"},
		{UID: "e1", At: base + minute, Message: "ERROR one"},
	}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	b.From = b.To
	b.To += minute
	b.Partial = true
	b.Events = []model.Event{{UID: "e2", At: b.From, Message: "ERROR two"}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	v := f.preview(1)
	if v.Protected != 2 || v.Eligible != 1 || v.Count != 1 {
		t.Fatal(v)
	}
	f.call("POST", "protection/cleanup", v.confirmation(), "", 200, nil)
	b.Partial = false
	f.call("POST", "agent/batch", b, key, 200, nil)
	if f.n("SELECT occurrences FROM alarms") != 2 || f.n("SELECT count(*) FROM logs") != 2 {
		t.Fatal("lost threshold or duplicate retry")
	}
}

func TestRetentionAutomaticOptInBoundariesAndBatchLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.db")
	f := start(t, path)
	at := now()
	watchForTest(t, f, at)
	if _, err := f.s.db.Exec(`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM i WHERE n<?)
 INSERT INTO logs(source_id,uid,time,level,message) SELECT 1,n,?+n,'info','old' FROM i`, cleanupLimit+2, at-day-cleanupLimit-2); err != nil {
		t.Fatal(err)
	}
	v := f.preview(1)
	if v.Count != cleanupLimit || v.Eligible < cleanupLimit+1 {
		t.Fatal(v)
	}
	request := v.confirmation()
	request["automatic"] = true
	f.call("PUT", "protection/retention", request, "", 200, nil)
	if f.n("SELECT count(*) FROM logs") != cleanupLimit+2 {
		t.Fatal("saving triggered immediate deletion")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	for _, want := range []int{2, 1, 1} {
		if err := f.s.cleanupExpired(t.Context(), at); err != nil {
			t.Fatal(err)
		}
		if f.n("SELECT count(*) FROM logs") != want {
			t.Fatal("wrong boundary or batch size")
		}
	}
	if f.n("SELECT time FROM logs") != int(at-day) || f.n("SELECT last_auto FROM archive_settings") != 1 {
		t.Fatal("wrong last cleanup")
	}
	v = f.preview(1)
	f.call("PUT", "protection/retention", retentionPolicy{Version: 2, Days: 30}, "", 200, nil)
	f.call("POST", "protection/cleanup", v.confirmation(), "", 409, nil)
	if err := f.s.cleanupExpired(t.Context(), at+90*day); err != nil || f.n("SELECT count(*) FROM logs") != 1 {
		t.Fatal("disabled cleanup ran")
	}
}

func TestCleanupGuardsAndRollback(t *testing.T) {
	f := start(t, ":memory:")
	for _, path := range []string{"protection", "protection/preview", "protection/retention", "protection/cleanup", "protection/mask-preview", "protection/masking"} {
		method := "POST"
		switch path {
		case "protection":
			method = "GET"
		case "protection/retention", "protection/masking":
			method = "PUT"
		}
		f.call(method, path, object{}, "", 401, nil)
	}
	base := now() - 3*day
	key := watchForTest(t, f, base)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: base, To: base + 10, Events: []model.Event{{UID: "one", At: base, Message: "old"}}}, key, 200, nil)
	for _, days := range []int{-1, 0, 3651} {
		f.call("POST", "protection/preview", object{"days": days}, "", 400, nil)
		f.call("PUT", "protection/retention", retentionPolicy{Days: days, Version: 1}, "", 400, nil)
	}
	f.call("PUT", "protection/retention", retentionPolicy{Days: 1, Automatic: true, Version: 1}, "", 400, nil)
	f.call("POST", "protection/cleanup", object{"days": 1, "version": 1, "confirm": true, "cutoff": now()}, "", 400, nil)
	v := f.preview(1)
	req := v.confirmation()
	req["confirm"] = false
	f.call("POST", "protection/cleanup", req, "", 400, nil)
	req = v.confirmation()
	req["days"] = 2
	f.call("POST", "protection/cleanup", req, "", 409, nil)
	v = f.preview(1)
	f.s.mu.Lock()
	for k, item := range f.s.previews {
		item.Expires = now() - minute
		f.s.previews[k] = item
	}
	f.s.mu.Unlock()
	f.call("POST", "protection/cleanup", v.confirmation(), "", 409, nil)
	v = f.preview(1)
	f.login()
	f.call("POST", "protection/cleanup", v.confirmation(), "", 409, nil)
	v = f.preview(1)
	if _, err := f.s.db.Exec(`CREATE TRIGGER broken BEFORE UPDATE ON archive_settings BEGIN SELECT RAISE(ABORT,'rollback'); END`); err != nil {
		t.Fatal(err)
	}
	f.call("POST", "protection/cleanup", v.confirmation(), "", 500, nil)
	if f.n("select count(*) from logs") != 1 || f.n("select log_floor from archive_settings") != 0 {
		t.Fatal("failed to roll back")
	}
}

func TestCleanupMessageLimitAndUntrackedSource(t *testing.T) {
	f := start(t, ":memory:")
	watchForTest(t, f, now())
	f.call("PATCH", "sources/1", object{"tracked": false}, "", 200, nil)
	// Nine 2 MiB messages must require two separate confirmations, regardless
	// of the row limit. A stopped watch no longer needs a retry window.
	if _, err := f.s.db.Exec(`UPDATE sources SET cursor=0;
 WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM i WHERE n<9)
 INSERT INTO logs(source_id,uid,time,level,message) SELECT 1,n,n,'info',zeroblob(2097152) FROM i`); err != nil {
		t.Fatal(err)
	}
	v := f.preview(1)
	if v.Count != 8 || v.Bytes != cleanupBytes || v.Eligible != 9 {
		t.Fatal(v)
	}
	f.call("POST", "protection/cleanup", v.confirmation(), "", 200, nil)
	if f.n("SELECT count(*) FROM logs WHERE time=9") != 1 || f.n("SELECT tracked FROM sources") != 0 {
		t.Fatal("cleanup exceeded its preview or modified tracking")
	}
}

func TestProtectionDemoPreviewOnly(t *testing.T) {
	s, err := Open("", "", true)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	for _, path := range []string{"cleanup", "masking", "retention", "preview"} {
		method, want := "PUT", 403
		if path == "cleanup" || path == "preview" {
			method = "POST"
		}
		if path == "preview" {
			want = 200
		}
		r := httptest.NewRequest(method, "/api/v1/protection/"+path, strings.NewReader(`{"days":1}`))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.Handler(nil).ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "ticket") {
			t.Fatal(path, w.Code, w.Body)
		}
	}
}
