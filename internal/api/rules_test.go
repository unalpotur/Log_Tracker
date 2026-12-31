package api

import (
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

func checkoutRules() ruleSet {
	return ruleSet{
		Mode: "extend", Join: "any",
		Groups: []ruleGroup{
			{Join: "all", Conditions: []ruleCondition{{Type: "contains", Value: "checkout"}, {Type: "regex", Value: `(?i)status=5[0-9]{2}\b`}}},
			{Join: "any", Conditions: []ruleCondition{{Type: "level", Value: "warning"}, {Type: "contains", Value: "Bağlantı"}}},
		},
		Exclude: []ruleCondition{{Type: "contains", Value: "probe"}, {Type: "regex", Value: `^test-\d+`}},
	}
}

func TestRuleDecisions(t *testing.T) {
	for _, tc := range []struct{ mode, join, level, msg, want string }{
		{"extend", "any", "info", "CHECKOUT Status=503", "custom"},
		{"extend", "any", "info", "checkout status=5039", "none"},
		{"extend", "any", "info", "health status=503", "none"},
		{"extend", "any", "info", "Bağlantı yavaş", "custom"},
		{"extend", "any", "info", "LEGACY", "custom"},
		{"extend", "any", "warning", "slow", "custom"},
		{"extend", "all", "warning", "slow", "none"},
		{"extend", "all", "warning", "checkout status=503", "custom"},
		{"extend", "all", "info", "checkout status=503", "none"},
		{"extend", "all", "error", "other", "error"},
		{"extend", "any", "error", "PrObE", "excluded"},
		{"extend", "any", "warning", "test-27 checkout status=503", "excluded"},
		{"extend", "any", "info", "probe legacy", "excluded"},
		{"filter", "any", "error", "other", "filtered"},
		{"filter", "any", "info", "LEGACY", "filtered"},
		{"filter", "all", "error", "checkout status=503", "filtered"},
		{"filter", "all", "error", "checkout status=503 Bağlantı", "error"},
		{"filter", "any", "warning", "slow", "custom"},
		{"filter", "all", "critical", "probe", "critical"},
	} {
		r := checkoutRules()
		r.Mode, r.Join = tc.mode, tc.join
		if p := r.prepare(" legacy "); p != nil {
			t.Fatal(p)
		}
		if got := r.decide(tc.level, tc.msg, 1); got != tc.want {
			t.Errorf("%+v got %s", tc, got)
		}
	}
}

func TestRulePreviewAndValidation(t *testing.T) {
	f := start(t, ":memory:")
	f.call("POST", "rules/preview", object{"message": "test"}, "", 401, nil)
	token := watchForTest(t, f, now()-minute)
	r := checkoutRules()
	p := policy{Threshold: 3, Window: 5}
	body := object{"rules": r, "policy": p, "message": "ERROR checkout status=503"}
	var preview struct{ Level, Decision string }
	f.call("POST", "rules/preview", body, "", 200, &preview)
	if preview.Level != "error" || preview.Decision != "threshold" {
		t.Fatal(preview)
	}
	body["message"] = `{"level":"info","message":"checkout STATUS=503"}`
	f.call("POST", "rules/preview", body, "", 200, &preview)
	if preview.Level != "info" || preview.Decision != "custom" {
		t.Fatal(preview)
	}
	body["message"] = "FATAL probe"
	f.call("POST", "rules/preview", body, "", 200, &preview)
	if preview.Decision != "critical" {
		t.Fatal(preview)
	}
	for _, bad := range []object{{"message": " "}, {"message": strings.Repeat("a", 16385)}, {"message": "x", "level": "invalid"}, {"message": "x", "policy": policy{Threshold: 0}}} {
		f.call("POST", "rules/preview", bad, "", 400, nil)
	}
	if f.n("SELECT count(*) FROM logs") != 0 || f.n("SELECT count(*) FROM alarms") != 0 || f.n("SELECT count(*) FROM deliveries") != 0 || f.n("SELECT count(*) FROM source_rules") != 0 {
		t.Fatal("testing a rule must not change the database")
	}
	f.call("PATCH", "sources/1", object{"rule": "legacy", "rules": r, "policy": p}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"rules": r, "tracked": true}, "", 400, nil)
	f.call("PATCH", "sources/404", object{"rules": r}, "", 404, nil)
	for _, change := range []func(*ruleSet){
		func(r *ruleSet) { r.Groups[0].Conditions[1].Value = "[" },
		func(r *ruleSet) { r.Groups[1].Join = "xor" },
		func(r *ruleSet) { r.Join = "xor" },
		func(r *ruleSet) { r.Mode = "unknown" },
		func(r *ruleSet) { r.Mode = "filter"; r.Groups = nil },
		func(r *ruleSet) { r.Groups = make([]ruleGroup, 7) },
		func(r *ruleSet) { r.Groups[0].Conditions = nil },
		func(r *ruleSet) { r.Groups[0].Conditions = make([]ruleCondition, 7) },
		func(r *ruleSet) { r.Exclude = make([]ruleCondition, 9) },
		func(r *ruleSet) { r.Exclude[0].Type = "level"; r.Exclude[0].Value = "info" },
		func(r *ruleSet) { r.Exclude[0].Value = " " },
		func(r *ruleSet) { r.Exclude[1].Value = "(" },
		func(r *ruleSet) { r.Groups[0].Conditions[0].Type = "unsupported" },
		func(r *ruleSet) { r.Groups[0].Conditions[0].Value = strings.Repeat("ü", 129) },
		func(r *ruleSet) { r.Groups[1].Conditions[0].Value = "trace" },
	} {
		draft := checkoutRules()
		change(&draft)
		var failure ruleProblem
		f.call("PATCH", "sources/1", object{"rules": draft, "rule": "changed", "policy": policy{Threshold: 1, Window: 5}, "healthEnabled": false}, "", 400, &failure)
		if failure.Field == "" || failure.Message == "" {
			t.Fatal(failure)
		}
		f.call("POST", "rules/preview", object{"rules": draft, "message": "sample"}, "", 400, nil)
	}
	f.call("POST", "agent/sync", model.Inventory{Host: "linux", Sources: []model.Source{{Kind: "service", Key: "app.service", Name: "service"}}}, token, 200, nil)
	var list []struct {
		Rule          string
		Rules         *ruleSet
		Policy        policy
		HealthEnabled bool
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &list)
	if len(list) != 1 || list[0].Rule != "legacy" || !list[0].HealthEnabled || list[0].Policy != p || list[0].Rules.Groups[0].Conditions[1].Value != r.Groups[0].Conditions[1].Value {
		t.Fatal("invalid draft overwrote a saved setting", list)
	}
}

func TestRulesIngestRestartAndClear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.db")
	f := start(t, path)
	t0 := now() - minute
	key := watchForTest(t, f, t0)
	r := checkoutRules()
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/hook", Enabled: true}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"rules": r}, "", 200, nil)
	f.call("PATCH", "sources/1", object{"rule": "legacy"}, "", 200, nil)
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	b := model.Batch{SourceID: 1, From: t0, To: t0 + 400, Partial: true, Events: []model.Event{
		{UID: "a", At: t0, Level: "warning", Message: "checkout status=500"},
		{UID: "b", At: t0 + 1, Level: "warning", Message: "checkout status=500"},
		{UID: "c", At: t0 + 2, Message: "ERROR probe"},
		{UID: "d", At: t0 + 3, Message: "FATAL probe"},
		{UID: "e", At: t0 + 4, Message: "test-9 legacy"},
		{UID: "f", At: t0 + 5, Message: "LEGACY"},
	}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	b.Partial = false
	f.call("POST", "agent/batch", b, key, 200, nil)
	if f.n("SELECT count(*) FROM logs") != 6 || f.n("SELECT count(*) FROM alarms") != 3 ||
		f.n("SELECT occurrences FROM alarms WHERE message='checkout status=500' AND severity='custom'") != 2 ||
		f.n("SELECT count(*) FROM alarms WHERE severity='critical'") != 1 ||
		f.n("SELECT count(*) FROM log_exclusions") != 2 {
		t.Fatal("duplicate alert or filtered log lost")
	}
	for _, e := range f.deliver(3) {
		if e.Event != "opened" {
			t.Fatal(e)
		}
	}
	var logs struct {
		Rows []struct{ Level, Message, Exclusion string }
	}
	f.call("GET", "logs?q=probe&level=error", nil, "", 200, &logs)
	if len(logs.Rows) != 1 || logs.Rows[0].Exclusion != "excluded" || logs.Rows[0].Message != "ERROR probe" {
		t.Fatal(logs)
	}
	f.call("PATCH", "sources/1", object{"rules": object{}}, "", 200, nil)
	b.From, b.To = b.To, b.To+400
	b.Events = []model.Event{{UID: "g", At: b.From, Message: "ERROR probe"}, {UID: "h", At: b.From + 1, Message: "checkout status=500"}, {UID: "i", At: b.From + 2, Message: "legacy"}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	if f.n("SELECT count(*) FROM source_rules") != 0 || f.n("SELECT count(*) FROM alarms") != 5 || f.n("SELECT count(*) FROM log_exclusions") != 2 {
		t.Fatal("clearing groups must restore the original text and error behavior")
	}
}

func TestRulesUpgradeAndRollback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "previous.db")
	f := start(t, path)
	t0 := now() - minute
	key := watchForTest(t, f, t0)
	f.call("PATCH", "sources/1", object{"rule": "legacy"}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: t0, To: t0 + 100, Events: []model.Event{
		{UID: "old", At: t0, Message: "INFO legacy"},
	}}
	f.call("POST", "agent/batch", b, key, 200, nil)
	// Recreate the phase 8 schema, keeping its logs, watch and open alarm.
	if _, err := f.s.db.Exec("DROP TABLE log_exclusions; DROP TABLE source_rules"); err != nil {
		t.Fatal(err)
	}
	f.h.Close()
	f.s.Close()
	f = start(t, path)
	f.login()
	if f.n("SELECT count(*) FROM source_rules") != 0 || f.n("SELECT count(*) FROM log_exclusions") != 0 {
		t.Fatal("upgrade must not reclassify past events")
	}
	f.call("PATCH", "sources/1", object{"rules": checkoutRules()}, "", 200, nil)
	b.From, b.To = b.To, b.To+100
	b.Events = []model.Event{
		{UID: "except", At: b.From, Message: "ERROR probe"},
		{UID: "new", At: b.From + 1, Message: "INFO legacy"},
		{UID: "invalid", At: b.To, Message: "outside the batch"},
	}
	f.call("POST", "agent/batch", b, key, 400, nil)
	if f.n("SELECT count(*) FROM logs") != 1 || f.n("SELECT count(*) FROM log_exclusions") != 0 ||
		f.n("SELECT occurrences FROM alarms WHERE id=1") != 1 {
		t.Fatal("partial changes survived a rejected batch")
	}
	b.Events = b.Events[:2]
	f.call("POST", "agent/batch", b, key, 200, nil)
	if f.n("SELECT count(*) FROM logs") != 3 || f.n("SELECT count(*) FROM log_exclusions") != 1 ||
		f.n("SELECT occurrences FROM alarms WHERE id=1 AND severity='custom'") != 2 {
		t.Fatal("watch, exclusion or legacy rule did not survive upgrade and retry")
	}
}

func TestRuleThresholdAcrossFragments(t *testing.T) {
	f := start(t, ":memory:")
	t0 := now() - minute
	key := watchForTest(t, f, t0)
	p := policy{Threshold: 2, Window: 2}
	f.call("PATCH", "sources/1", object{"policy": p}, "", 200, nil)
	b := model.Batch{SourceID: 1, From: t0, To: t0 + 5000}
	send := func(id, msg string, partial bool) {
		t.Helper()
		b.Partial = partial
		b.Events = []model.Event{{UID: id, At: b.From + 1, Level: "error", Message: msg}}
		f.call("POST", "agent/batch", b, key, 200, nil)
		if !partial {
			b.From, b.To = b.To, b.To+5000
		}
	}
	send("pre", "before rule", false)
	r := checkoutRules()
	r.Mode = "filter"
	f.call("PATCH", "sources/1", object{"rules": r}, "", 200, nil)
	send("irrelevant", "unrelated", true)
	send("irrelevant", "unrelated", true)
	send("probe", "checkout status=502 probe", true)
	send("ok1", "checkout status=502", false)
	send("other", "unrelated", false)
	f.call("PATCH", "sources/1", object{"rules": r, "policy": p}, "", 200, nil)
	if f.n("SELECT count(*) FROM alarms") != 0 || f.n("SELECT count(*) FROM log_exclusions WHERE reason='filtered'") != 2 {
		t.Fatal("excluded, filtered or pre-rule error entered the window")
	}
	send("ok2", "checkout status=503", false)
	if f.n("SELECT occurrences FROM alarms") != 2 {
		t.Fatal("missing qualifying tail")
	}
	send("other2", "unrelated", false)
	if f.n("SELECT occurrences FROM alarms") != 2 {
		t.Fatal("filtered event incremented open alarm")
	}
	send("ok3", "checkout status=503", false)
	if f.n("SELECT occurrences FROM alarms") != 3 || f.n("SELECT count(*) FROM logs") != 8 {
		t.Fatal("unexpected window totals")
	}
}
