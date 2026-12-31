package api

import (
	"fmt"
	"path/filepath"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func (f *fixture) snapshot(token string, sources ...model.Source) []model.Watch {
	f.t.Helper()
	var watches []model.Watch
	f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: sources}, token, 200, &watches)
	return watches
}

func dockerItem(key, name, project string) model.Source {
	s := model.Source{Kind: "docker", Key: key, Name: name, State: "running"}
	if project != "" {
		s.Compose = &model.Compose{Project: project, Service: "face-engine"}
	}
	return s
}

func TestDockerComposeReplacement(t *testing.T) {
	db := filepath.Join(t.TempDir(), "docker.db")
	f := start(t, db)
	f.login()
	token := f.register("box")
	old := dockerItem("old", "face-engine", "corvo")
	f.snapshot(token, old)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	p := policy{Threshold: 2, Window: 5, Repeat: 7, Quiet: 8}
	f.call("PATCH", "sources/1", object{"rule": "timeout", "rules": checkoutRules(), "policy": p, "healthEnabled": true}, "", 200, nil)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/hook", Enabled: true}, "", 200, nil)
	started := f.snapshot(token, old)[0].From
	b := model.Batch{SourceID: 1, DockerKey: "old", From: started, To: started + 10, Events: []model.Event{
		{At: started, UID: "a", Message: "ERROR disk"}, {At: started, UID: "b", Message: "ERROR probe"},
	}}
	f.call("POST", "agent/batch", b, token, 200, nil)
	f.snapshot(token)
	f.snapshot(token)
	if f.n("SELECT count(*) FROM alarms WHERE category='container_down' AND resolved IS NULL") != 1 {
		t.Fatal("missing outage")
	}
	next := dockerItem("new", "renamed", "corvo")
	next.Detail = "app:v2"
	watches := f.snapshot(token, dockerItem("unrelated", "face-engine", "other"), next)
	if len(watches) != 1 || watches[0].ID != 1 || watches[0].Key != "new" || watches[0].From != b.To {
		t.Fatal(watches)
	}
	if f.n("SELECT count(*) FROM alarms WHERE source_id=1 AND category='container_down' AND resolution='recovered'") != 1 {
		t.Fatal("health was not restored")
	}
	b.From, b.To = b.To, b.To+5
	b.Events = []model.Event{{At: b.From, UID: "a", Message: "ERROR disk"}, {At: b.From, UID: "b", Message: "INFO checkout status=503"}}
	f.call("POST", "agent/batch", b, token, 409, nil)
	b.DockerKey = "new"
	b.Partial = true
	f.call("POST", "agent/batch", b, token, 200, nil)
	b.Partial = false
	f.call("POST", "agent/batch", b, token, 200, nil)
	if f.n("SELECT count(*) FROM logs WHERE source_id=1") != 4 || f.n("SELECT count(*) FROM log_exclusions") != 1 ||
		f.n("SELECT count(*) FROM alarms WHERE source_id=1 AND severity='custom'") != 1 ||
		f.n("SELECT count(*) FROM alarms WHERE source_id=1 AND occurrences=2") != 1 ||
		f.n("SELECT count(*) FROM deliveries WHERE event='recovered'") != 1 {
		t.Fatal("lost log, deduplication, rules, threshold, or delivery state")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, db)
	f.login()
	f.snapshot(token, next)
	var list []struct {
		ID, Since, Cursor                          int64
		Name, Key, Detail, Rule                    string
		Policy                                     policy
		Compose                                    model.Compose
		FollowReplacements, HealthEnabled, Tracked bool
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &list)
	s := list[0]
	if s.ID != 1 || s.Since != started || s.Cursor != b.To || s.Name != next.Name || s.Key != next.Key || s.Detail != next.Detail || s.Rule != "timeout" || s.Policy != p || !s.FollowReplacements || !s.HealthEnabled || !s.Tracked || s.Compose != *next.Compose {
		t.Fatal(s)
	}
	var history struct {
		Rows []struct {
			OldKey, NewKey, OldName, NewName, Method string
			At                                       int64
		}
	}
	f.call("GET", "sources/1/replacements", nil, "", 200, &history)
	if len(history.Rows) != 1 {
		t.Fatal(history)
	}
	h := history.Rows[0]
	if h.OldKey != "old" || h.NewKey != "new" || h.OldName != old.Name || h.NewName != next.Name || h.Method != "compose" || h.At < started {
		t.Fatal(h)
	}
}

func TestLegacyDockerInventory(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	token, other := f.register("local"), f.register("remote")
	old := dockerItem("old", "face-engine", "")
	next := dockerItem("new", "face-engine", "")
	// A previously missing ID and a separately discovered, unused replacement.
	f.snapshot(token, old)
	f.call("PATCH", "sources/1", object{"tracked": true, "followReplacements": false}, "", 200, nil)
	f.snapshot(token, next)
	f.snapshot(other, next)
	if f.n("SELECT count(*) FROM sources WHERE name='face-engine'") != 3 {
		t.Fatal("fixed ID changed")
	}
	f.exec("DELETE FROM docker_tracking") // simulate upgrade from copies with no tracking metadata
	if len(f.snapshot(other, next)) != 0 {
		t.Fatal("crossed agent boundaries")
	}
	if w := f.snapshot(token, next); len(w) != 1 || w[0].Key != "new" || w[0].ID != 1 {
		t.Fatal(w)
	}
	if f.n("SELECT count(*) FROM docker_replacements WHERE source_id=1 AND method='name' AND retired_id=2") != 1 ||
		f.n("SELECT count(*) FROM sources WHERE agent_id=2 AND tracked=0 AND present=1") != 1 || f.n("SELECT count(*) FROM sources WHERE agent_id=1") != 1 {
		t.Fatal("incorrect migration")
	}
	f.call("PATCH", "sources/2", object{"tracked": true}, "", 404, nil)
	next.Compose = &model.Compose{Project: "corvo", Service: "face-engine"}
	f.snapshot(token, next)
	next.Compose = nil
	f.snapshot(token, next)
	next.Key = "third"
	if w := f.snapshot(token, next); len(w) != 0 {
		t.Fatal("lost known Compose identity", w)
	}
	next.Compose = &model.Compose{Project: "corvo", Service: "face-engine"}
	if w := f.snapshot(token, next); len(w) != 1 || w[0].Key != "third" {
		t.Fatal(w)
	}
	if f.n("SELECT count(*) FROM docker_replacements WHERE method='compose'") != 1 {
		t.Fatal("Compose identity wasn't used")
	}
}

func TestDockerReplacementGuards(t *testing.T) {
	one := dockerItem("job", "face-engine", "corvo")
	one.Compose.OneOff = true
	old := dockerItem("old", "face-engine", "corvo")
	next := dockerItem("new", "face-engine", "corvo")
	replica := dockerItem("replica", "worker-2", "corvo")
	replica.State = "exited"
	legacy := dockerItem("old", "face-engine", "")
	for _, tc := range []struct {
		name     string
		old      model.Source
		snapshot []model.Source
	}{
		{"different-project", old, []model.Source{dockerItem("new", "face-engine", "dev")}},
		{"different-service", old, []model.Source{{Kind: "docker", Name: "face-engine", Key: "new", Compose: &model.Compose{Project: "corvo", Service: "other"}}}},
		{"missing-labels", old, []model.Source{dockerItem("new", "face-engine", "")}},
		{"replicas", old, []model.Source{next, replica}},
		{"name-to-replicas", legacy, []model.Source{next, replica}},
		{"duplicate-name", legacy, []model.Source{next, dockerItem("another", "face-engine", "")}},
		{"compose-run", legacy, []model.Source{one}},
		{"one-off", one, []model.Source{next}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := start(t, ":memory:")
			f.login()
			token := f.register("linux")
			f.snapshot(token, tc.old)
			f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
			for range 2 {
				if w := f.snapshot(token, tc.snapshot...); len(w) != 0 {
					t.Fatal(w)
				}
			}
			if f.n("SELECT count(*) FROM sources WHERE id=1 AND tracked=1 AND present=0 AND issue!=''") != 1 ||
				f.n("SELECT count(*) FROM docker_replacements") != 0 {
				t.Fatal("missing conflict or unexpected migration")
			}
		})
	}
}

func TestDockerSnapshotSafety(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	token := f.register("test")
	old, next := dockerItem("old", "worker", "corvo"), dockerItem("new", "renamed", "corvo")
	f.snapshot(token, old)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: []model.Source{next, next}}, token, 400, nil)
	if f.n("SELECT count(*) FROM sources WHERE id=1 AND present=1") != 1 {
		t.Fatal("invalid inventory committed")
	}
	f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: []model.Source{next}, Issue: model.DockerInventoryIssue}, token, 200, nil)
	if f.n("SELECT count(*) FROM docker_replacements") != 0 {
		t.Fatal("incomplete discovery moved watch")
	}
	if w := f.snapshot(token, next, old); len(w) != 1 || w[0].Key != "old" {
		t.Fatal("existing ID lost precedence", w)
	}
	if w := f.snapshot(token, next); len(w) != 0 {
		t.Fatal("followed surviving replica", w)
	}
	f.snapshot(token, old)
	f.call("PATCH", "sources/2", object{"rule": "protected"}, "", 200, nil)
	if w := f.snapshot(token, next); len(w) != 0 || f.n("SELECT count(*) FROM sources WHERE id=2 AND rule='protected'") != 1 {
		t.Fatal("configured target overwritten", w)
	}
	f.call("PATCH", "sources/2", object{"rule": ""}, "", 200, nil)
	f.call("PATCH", "sources/2", object{"tracked": true}, "", 200, nil)
	if w := f.snapshot(token, next); len(w) != 1 || w[0].ID != 2 {
		t.Fatal("active target overwritten", w)
	}
	f.call("PATCH", "sources/2", object{"tracked": false}, "", 200, nil)
	if w := f.snapshot(token, next); len(w) != 0 {
		t.Fatal("previously tracked target overwritten", w)
	}
}

func TestCompetingDockerWatches(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	token := f.register("rivals")
	a, b := dockerItem("a", "worker", ""), dockerItem("b", "worker", "")
	f.snapshot(token, a, b)
	for _, path := range []string{"sources/1", "sources/2"} {
		f.call("PATCH", path, object{"tracked": true}, "", 200, nil)
	}
	if w := f.snapshot(token, dockerItem("c", "worker", "")); len(w) != 0 || f.n("SELECT count(*) FROM sources WHERE issue!=''") != 2 {
		t.Fatal("competing watches", w)
	}
}

func TestDockerPreferenceAndHistory(t *testing.T) {
	f := start(t, ":memory:")
	token := watchForTest(t, f, now())
	f.call("PATCH", "sources/1", object{"followReplacements": false}, "", 400, nil)
	f.call("GET", "sources/1/replacements", nil, "", 404, nil)
	f.snapshot(token, dockerItem("first", "worker", ""))
	f.call("GET", "sources/2/replacements?before=-1", nil, "", 400, nil)
	f.call("PATCH", "sources/2", object{"tracked": true}, "", 200, nil)
	for i := range 21 {
		f.snapshot(token, dockerItem(fmt.Sprint(i), "worker", ""))
	}
	var page struct {
		Rows []struct{ ID int }
		More bool
	}
	f.call("GET", "sources/2/replacements", nil, "", 200, &page)
	if len(page.Rows) != 20 || page.Rows[19].ID != 2 || !page.More {
		t.Fatal(page)
	}
	f.call("GET", "sources/2/replacements?before=2", nil, "", 200, &page)
	if len(page.Rows) != 1 || page.Rows[0].ID != 1 || page.More {
		t.Fatal(page)
	}
	f.snapshot(token, dockerItem("20", "worker", ""), dockerItem("other", "db", ""))
	if f.n("SELECT id FROM sources WHERE key='other'") != 24 {
		t.Fatal("retired ID reused")
	}
	f.call("PATCH", "sources/2", object{"tracked": false}, "", 200, nil)
	if w := f.snapshot(token, dockerItem("21", "worker", "")); len(w) != 0 ||
		f.n("SELECT count(*) FROM docker_replacements") != 21 {
		t.Fatal("a disabled watch followed its replacement", w)
	}
}

func TestDockerFixedThenAutomatic(t *testing.T) {
	f := start(t, ":memory:")
	f.login()
	token := f.register("local")
	old, next := dockerItem("old", "worker", ""), dockerItem("new", "worker", "")
	f.snapshot(token, old)
	f.call("PATCH", "sources/1", object{"followReplacements": false}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"tracked": true}, "", 200, nil)
	if w := f.snapshot(token, next); len(w) != 0 {
		t.Fatal("fixed watch moved", w)
	}
	f.call("PATCH", "sources/1", object{"followReplacements": true}, "", 200, nil)
	if w := f.snapshot(token, next); len(w) != 1 || w[0].ID != 1 || w[0].Key != "new" {
		t.Fatal("watch was not resumed", w)
	}
	next.Key = "another"
	next.Compose = &model.Compose{Service: "worker"}
	f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: []model.Source{next}}, token, 400, nil)
	if f.n("SELECT count(*) FROM sources WHERE id=1 AND key='new' AND present=1 AND tracked=1") != 1 {
		t.Fatal("malformed labels changed inventory")
	}
}
