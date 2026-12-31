package api

import (
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"logscope/internal/model"
	"logscope/internal/notify"
)

const previewPath = "notification-routing/preview"
const targetsPath = "notification-routing/targets"
const webhookRouting = "notifications/webhook/routing"

func (f *fixture) routing(kind string) routingPolicy {
	f.t.Helper()
	var response struct {
		Channels []struct {
			Kind    string
			Routing routingPolicy
		}
	}
	f.call("GET", "notifications", nil, "", 200, &response)
	for _, ch := range response.Channels {
		if ch.Kind == kind {
			return ch.Routing
		}
	}
	f.t.Fatal("missing channel", kind)
	return routingPolicy{}
}

func (f *fixture) route(kind string, rules ...routingRule) int {
	f.t.Helper()
	current := f.routing(kind)
	p := routingPolicy{Version: current.Version, Mode: "filtered", Rules: rules}
	if len(rules) == 0 {
		p.Mode = "all"
		p.Rules = []routingRule{}
	}
	var saved struct {
		Version   int64
		Cancelled int
	}
	f.call("PUT", "notifications/"+kind+"/routing", p, "", 200, &saved)
	p.Version++
	if saved.Version != p.Version || !reflect.DeepEqual(f.routing(kind), p) {
		f.t.Fatal("policy not persisted", p)
	}
	return saved.Cancelled
}

func (f *fixture) previewRoutes(agent, source int64, typ string) map[string]bool {
	f.t.Helper()
	var out struct {
		Channels []struct {
			Kind    string
			Matched bool
		}
	}
	f.call("POST", previewPath, object{"agentId": agent, "sourceId": source, "type": typ}, "", 200, &out)
	result := map[string]bool{}
	for _, c := range out.Channels {
		result[c.Kind] = c.Matched
	}
	if len(result) != 3 {
		f.t.Fatal("incomplete preview", result)
	}
	return result
}

func TestRoutingValidationAndAudit(t *testing.T) {
	f := start(t, ":memory:")
	f.call("GET", targetsPath, nil, "", 401, nil)
	f.call("POST", previewPath, object{}, "", 401, nil)
	f.call("PUT", webhookRouting, object{}, "", 401, nil)
	demo := maintenanceFixture(t, true)
	demo.call("GET", targetsPath, nil, "", 404, nil)
	demo.call("PUT", webhookRouting, object{}, "", 404, nil)
	demo.call("POST", previewPath, object{}, "", 404, nil)
	watchForTest(t, f, now()-minute)
	f.register("another")
	f.exec("INSERT INTO sources(agent_id,kind,key,name,state,detail,tracked) VALUES(1,'docker','k','face-engine','running','',1),(1,'service','untracked','ignored','running','',0)")
	f.edit("POST", "groups", object{"name": "Pilot", "agentIds": []int{1}}, 200)
	for _, role := range []string{"operator", "viewer"} {
		f.edit("POST", "users", userEdit(role, role, 1), 200)
		user := f.signIn(role, personalPassword, 200)
		user.call("GET", targetsPath, nil, "", 403, nil)
		user.call("POST", previewPath, object{}, "", 403, nil)
		user.call("PUT", webhookRouting, object{}, "", 403, nil)
	}
	var options struct {
		Groups, Sources []struct {
			ID, AgentID int64
			Name, Kind  string
		}
	}
	f.call("GET", targetsPath, nil, "", 200, &options)
	if len(options.Groups) != 1 || len(options.Sources) != 2 || options.Sources[1].Kind != "docker" || options.Sources[1].AgentID != 1 {
		t.Fatal(options)
	}
	p := f.routing("webhook")
	if p.Mode != "all" || p.Version < 1 || len(p.Rules) != 0 {
		t.Fatal(p)
	}
	f.call("PUT", "notifications/other/routing", p, "", 404, nil)
	rule := routingRule{Scope: "source", AgentID: 1, SourceID: 2, Types: []string{"error", "container_down"}}
	for _, invalid := range []routingPolicy{
		{}, {Version: p.Version, Mode: "filtered"}, {Version: p.Version, Mode: "all", Rules: []routingRule{rule}},
		{Version: p.Version, Mode: "filtered", Rules: []routingRule{rule, rule}},
		{Version: p.Version, Mode: "filtered", Rules: make([]routingRule, 33)},
	} {
		f.call("PUT", webhookRouting, invalid, "", 400, nil)
	}
	p.Mode = "filtered"
	for _, invalid := range []routingRule{
		{Scope: "all", AgentID: 1, Types: []string{"critical"}}, {Scope: "agent", AgentID: 1, Types: []string{"critical", "critical"}},
		{Scope: "source", AgentID: 1, SourceID: 1, Types: []string{"container_down"}},
		{Scope: "source", AgentID: 1, SourceID: 2, Types: []string{"gpu_driver"}},
		{Scope: "all", Types: []string{"fake-private"}}, {Scope: "group", GroupID: 1}, {Scope: "agent", Types: []string{"error"}},
	} {
		p.Rules = []routingRule{invalid}
		f.call("PUT", webhookRouting, p, "", 400, nil)
	}
	for _, missing := range []routingRule{
		{Scope: "source", AgentID: 2, SourceID: 1, Types: []string{"error"}},
		{Scope: "source", AgentID: 1, SourceID: 3, Types: []string{"error"}},
		{Scope: "group", GroupID: 77, Types: []string{"error"}},
	} {
		p.Rules = []routingRule{missing}
		f.call("PUT", webhookRouting, p, "", 404, nil)
	}
	for _, test := range []object{
		{"agentId": 1, "type": "error"}, {"agentId": 1, "sourceId": 2, "type": "agent_offline"},
		{"agentId": 1, "sourceId": 1, "type": "container_down"}, {"agentId": 1, "type": "fake-private"},
	} {
		f.call("POST", previewPath, test, "", 400, nil)
	}
	f.call("POST", previewPath, object{"agentId": 2, "sourceId": 1, "type": "error"}, "", 404, nil)
	f.route("webhook", rule)
	p.Rules = []routingRule{rule}
	f.call("PUT", webhookRouting, p, "", 409, nil)
	audit := f.audit("category=notification")
	checkAuditPrivacy(t, audit, "fake-private", "face-engine")
	if len(audit) < 2 || audit[0].Outcome != "rejected" || audit[1].Action != "notification.routing" || audit[1].Target != "Webhook" {
		t.Fatal(audit)
	}
	if f.n("SELECT count(*) FROM deliveries") != 0 || f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("preview changed state")
	}
}

func TestRoutingPreviewAndDispatch(t *testing.T) {
	file := filepath.Join(t.TempDir(), "routes.db")
	f := start(t, file)
	at := now() - minute
	key := watchForTest(t, f, at)
	second := f.register("second")
	f.snapshot(second)
	f.edit("POST", "groups", object{"name": "Pilot", "agentIds": []int{1}}, 200)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/private-path", Enabled: true}, "", 200, nil)
	f.call("PUT", "notifications/telegram", notify.Config{Enabled: true, Token: "123456:" + strings.Repeat("x", 30), Chat: "12345"}, "", 200, nil)
	f.call("PUT", "notifications/email", notify.Config{Enabled: true, Host: "example.org", Port: 465, Mode: "tls", From: "a@example.org", To: "b@example.org"}, "", 200, nil)
	f.route("webhook", routingRule{Scope: "group", GroupID: 1, Types: []string{"error", "gpu_driver"}}, routingRule{Scope: "source", AgentID: 1, SourceID: 1, Types: []string{"error", "custom"}})
	f.route("telegram", routingRule{Scope: "agent", AgentID: 1, Types: []string{"critical", "agent_offline"}})
	f.route("email", routingRule{Scope: "all", Types: []string{"gpu_driver"}})
	for _, v := range []struct {
		agent, source int64
		typ, want     string
	}{
		{1, 1, "error", "webhook"}, {1, 1, "critical", "telegram"}, {1, 1, "custom", "webhook"}, {1, 1, "service_down", ""},
		{1, 0, "agent_offline", "telegram"}, {2, 0, "agent_offline", ""}, {1, 0, "gpu_driver", "email webhook"}, {2, 0, "gpu_driver", "email"},
	} {
		matches := f.previewRoutes(v.agent, v.source, v.typ)
		for _, kind := range channels {
			if matches[kind] != strings.Contains(v.want, kind) {
				t.Fatal(v, matches)
			}
		}
	}
	if f.n("SELECT count(*) FROM deliveries") != 0 || f.n("SELECT count(*) FROM alarms") != 0 {
		t.Fatal("preview produced alerts")
	}
	f.call("PATCH", "sources/1", object{"rule": "custom event"}, "", 200, nil)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 3, Events: []model.Event{
		{UID: "a", At: at, Message: "ERROR message"}, {UID: "b", At: at + 1, Message: "PANIC"}, {UID: "c", At: at + 2, Message: "INFO custom event"},
	}}, key, 200, nil)
	drift := metricsFixture()
	drift.GPUDriver = &model.GPUDriver{Running: "580.178.04", Library: "580.196.07", Reader: "nvml"}
	for _, token := range []string{key, second} {
		f.call("POST", "agent/metrics", drift, token, 200, nil)
	}
	if f.n("SELECT count(*) FROM deliveries") != 6 || f.n("SELECT count(*) FROM alarms") != 5 {
		t.Fatal("duplicate or missing deliveries")
	}
	f.h.Close()
	f.s.Close()
	f = start(t, file)
	f.login()
	if p := f.routing("webhook"); len(p.Rules) != 2 {
		t.Fatal(p)
	}
	if sent := f.deliver(3); sent[0].Level != "error" || sent[1].Level != "custom" || sent[2].Category != "gpu_driver" || sent[2].Agent != "pilot" {
		t.Fatal(sent)
	}
	sink := &fixtureSender{}
	f.s.sender = sink
	for _, kind := range []string{"telegram", "email", "email"} {
		if ok, err := f.s.dispatch(t.Context(), kind); !ok || err != nil {
			t.Fatal(kind, err)
		}
	}
	if sink.events[0].Level != "critical" || sink.events[1].Category != "gpu_driver" || sink.events[2].Agent != "second" {
		t.Fatal(sink.events)
	}
	checkAuditPrivacy(t, f.audit("category=notification"), "private-path", "a@example.org", "b@example.org")
}

func TestRoutingMembershipAndRetry(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	f.edit("POST", "groups", object{"name": "Client", "agentIds": []int{1}}, 200)
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/hook", Enabled: true}, "", 200, nil)
	f.route("webhook", routingRule{Scope: "group", GroupID: 1, Types: []string{"error"}})
	batch := func(n int64) {
		f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at + n, To: at + n + 1, Events: []model.Event{{UID: fmt.Sprint(n), At: at + n, Message: fmt.Sprintf("ERROR retry %d", n)}}}, key, 200, nil)
	}
	batch(0)
	f.s.sender = &fixtureSender{err: errors.New("test")}
	if ok, err := f.s.dispatch(t.Context(), "webhook"); !ok || err != nil {
		t.Fatal(err)
	}
	w := f.plan(1, 0, 0)
	batch(1)
	f.call("POST", "notifications/webhook/test", object{}, "", 202, nil)
	f.edit("PUT", "groups/1", object{"name": "Client", "agentIds": []int{}}, 200)
	if f.n("SELECT count(*) FROM deliveries WHERE state='cancelled'") != 2 {
		t.Fatal("stale retry or maintenance hold escaped group reassignment")
	}
	f.edit("DELETE", "groups/1", object{}, 409)
	f.edit("POST", "groups", object{"name": "Other", "agentIds": []int{1}}, 200)
	if f.previewRoutes(1, 1, "error")["webhook"] {
		t.Fatal("old customer still matches")
	}
	batch(2)
	f.stop(w.ID, 200)
	f.exec("UPDATE deliveries SET next_at=0")
	if sent := f.deliver(1); sent[0].Event != "test" {
		t.Fatal(sent)
	}
	f.route("webhook")
	f.edit("DELETE", "groups/1", object{}, 200)
	f.call("POST", "alarms/3/resolve", object{}, "", 200, nil)
	f.deliver(0)
	batch(3)
	f.deliver(1)
	f.call("POST", "alarms/4/resolve", object{}, "", 200, nil)
	if sent := f.deliver(1); sent[0].Event != "resolved" {
		t.Fatal(sent)
	}
}

func TestRoutingChangeAtomicityAndMute(t *testing.T) {
	f := start(t, ":memory:")
	at := now() - minute
	key := watchForTest(t, f, at)
	before := f.routing("webhook")
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/hook", Enabled: true}, "", 200, nil)
	f.call("PUT", webhookRouting, before, "", 409, nil)
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 2, Events: []model.Event{
		{UID: "a", At: at, Message: "ERROR queued"}, {UID: "b", At: at + 1, Message: "CRITICAL queued"},
	}}, key, 200, nil)
	rule := routingRule{Scope: "all", Types: []string{"critical"}}
	p := f.routing("webhook")
	p.Mode = "filtered"
	p.Rules = []routingRule{rule}
	f.exec("CREATE TRIGGER fail_change BEFORE INSERT ON audit_events WHEN NEW.outcome='success' BEGIN SELECT RAISE(ABORT, 'test'); END")
	f.call("PUT", webhookRouting, p, "", 500, nil)
	if f.routing("webhook").Mode != "all" || f.n("SELECT count(*) FROM deliveries WHERE state='pending'") != 2 {
		t.Fatal("partially committed routing change")
	}
	f.exec("DROP TRIGGER fail_change")
	if f.route("webhook", rule) != 1 {
		t.Fatal("must cancel exactly one message")
	}
	if got := f.deliver(1); got[0].Level != "critical" {
		t.Fatal(got)
	}
	f.call("DELETE", "notifications/webhook", nil, "", 200, nil)
	if f.routing("webhook").Mode != "filtered" || f.previewRoutes(1, 1, "error")["webhook"] {
		t.Fatal("reset on credential removal")
	}
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org/new", Enabled: true}, "", 200, nil)
	f.call("POST", "alarms/2/resolve", object{}, "", 200, nil)
	f.deliver(0)
	f.call("PATCH", "sources/1", object{"policy": policy{Threshold: 1, Window: 5, Muted: true}}, "", 200, nil)
	w := f.plan(1, 1, 0)
	var result struct {
		Muted      bool
		PauseUntil int64
	}
	f.call("POST", previewPath, object{"agentId": 1, "sourceId": 1, "type": "critical"}, "", 200, &result)
	if !result.Muted || result.PauseUntil != w.Ends {
		t.Fatal(result)
	}
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at + 2, To: at + 3, Events: []model.Event{{UID: "c", At: at + 2, Message: "CRITICAL muted"}}}, key, 200, nil)
	f.deliver(0)
}
