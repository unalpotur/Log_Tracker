//go:build linux

package api

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/collector"
	"logscope/internal/model"
	"logscope/internal/notify"
)

// Opt in only. No existing source is selected. The API and its database are temporary.
func TestLocalPilot(t *testing.T) {
	if os.Getenv("LOGSCOPE_PILOT") != "1" {
		t.Skip("set LOGSCOPE_PILOT=1 to run the isolated Linux pilot")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	run := func(program string, args ...string) {
		t.Helper()
		if out, err := exec.CommandContext(ctx, program, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %s (%v)", program, out, err)
		}
	}
	name := fmt.Sprintf("logscope-test-%d", time.Now().UnixNano())
	image := os.Getenv("LOGSCOPE_TEST_IMAGE")
	if image == "" {
		image = "postgres:16-alpine"
	}
	script := `sleep 7
echo 'INFO logscope-probe'
echo 'ERROR logscope-probe' >&2
echo 'ERROR logscope-probe' >&2
echo 'INFO checkout status=502'
echo 'ERROR checkout status=502 healthcheck' >&2
echo 'INFO masking-probe token=sample-only'
sleep 45`
	f := start(t, filepath.Join(t.TempDir(), "pilot.db"))
	f.login()
	key := f.register(name)
	run("docker", "run", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "-d", "--name", name, "--entrypoint", "/bin/sh", image, "-c", script)
	defer exec.Command("docker", "rm", "-fv", name).Run()
	// An explicit description keeps systemd from echoing the probe's ERROR
	// command into its own unit start/stop messages.
	run("systemd-run", "--user", "--collect", "--description=Logscope sample", "--unit="+name, "/bin/sh", "-c", script)
	defer exec.Command("systemctl", "--user", "stop", name+".service").Run()
	c, err := collector.New(f.h.URL, key, collector.Local{User: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = c.Once(ctx); err != nil {
		t.Fatal(err)
	}
	var sources []struct {
		ID                int
		Kind, Name, Issue string
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &sources)
	rules := ruleSet{
		Groups: []ruleGroup{{Join: "all", Conditions: []ruleCondition{
			{Type: "contains", Value: "checkout"}, {Type: "regex", Value: `status=5[0-9]{2}\b`},
		}}},
		Exclude: []ruleCondition{{Type: "contains", Value: "healthcheck"}},
	}
	enabled := 0
	var routes []routingRule
	for _, s := range sources {
		if s.Name == name || s.Name == name+".service" {
			path := fmt.Sprintf("sources/%d", s.ID)
			f.call("PATCH", path, object{"rules": rules}, "", 200, nil)
			f.call("PATCH", path, object{"tracked": true}, "", 200, nil)
			types := []string{"custom"}
			if s.Kind == "docker" {
				types = []string{"error", "container_down"}
			}
			routes = append(routes, routingRule{Scope: "source", AgentID: 1, SourceID: int64(s.ID), Types: types})
			enabled++
		}
	}
	if enabled != 2 {
		t.Fatalf("expected two discovered test sources, got %d", enabled)
	}
	f.route("webhook", routes...)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/test"}, "", 200, nil)
	time.Sleep(10 * time.Second)
	live := f.openStream("?q=logscope-probe", "")
	nextFrame(t, live, 0, 0, true, false)
	for range 2 {
		if err = c.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var liveIDs []int64
	for len(liveIDs) < 6 {
		_, frame := readFrame(t, live)
		for _, row := range frame.Rows {
			liveIDs = append(liveIDs, row.ID)
		}
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &sources)
	for _, s := range sources {
		if strings.HasPrefix(s.Name, name) && s.Issue != "" {
			t.Errorf("%s: %s", s.Kind, s.Issue)
		}
	}
	var logs struct {
		Rows []logRow
	}
	f.call("GET", "logs?q=logscope-probe", nil, "", 200, &logs)
	var alarms struct {
		Rows []struct {
			Kind  string
			Count int
		}
	}
	f.call("GET", "alarms?q=logscope-probe", nil, "", 200, &alarms)
	if len(logs.Rows) != 6 || len(alarms.Rows) != 2 || alarms.Rows[0].Count != 2 || alarms.Rows[1].Count != 2 || alarms.Rows[0].Kind == alarms.Rows[1].Kind {
		t.Fatalf("unexpected sample: %#v %#v", logs, alarms)
	}
	t.Log("journal + Docker: 6 new entries, 2 open alarms, 2 occurrences each")
	if len(liveIDs) != len(logs.Rows) {
		t.Fatalf("unexpected number of streamed samples: %d", len(liveIDs))
	}
	for i, id := range liveIDs {
		if logs.Rows[len(logs.Rows)-1-i].ID != id {
			t.Fatal("live stream differs from archive")
		}
	}
	t.Log("live stream: all six sample IDs match the archive in insertion order")
	if f.n(`SELECT count(DISTINCT source_id) FROM alarms WHERE severity='custom' AND message='INFO checkout status=502' AND occurrences=1`) != 2 ||
		f.n(`SELECT count(DISTINCT source_id) FROM logs JOIN log_exclusions e ON e.log_id=logs.id
 WHERE level='error' AND message='ERROR checkout status=502 healthcheck' AND e.reason='excluded'`) != 2 ||
		f.n("SELECT count(*) FROM alarms WHERE message LIKE '%healthcheck%'") != 0 {
		t.Fatal("expected one custom checkout alarm and one archived exception per source")
	}
	t.Log("journal + Docker: 2 custom checkout alarms, 2 healthcheck errors archived without alarms")
	if f.n("SELECT count(DISTINCT source_id) FROM logs WHERE message='INFO masking-probe token=***'") != 2 ||
		f.n("SELECT count(*) FROM logs WHERE message LIKE '%token=sample-only%'") != 0 {
		t.Fatal("expected both probe tokens to be masked before archiving")
	}
	t.Log("journal + Docker: both sample tokens masked")
	for _, event := range f.deliver(2) {
		if !(event.Source == name && event.Level == "error" || event.Source == name+".service" && event.Level == "custom") {
			t.Fatal("unexpected notification", event)
		}
	}
	t.Log("Routed only the Docker error and systemd custom alert to the local test receiver")

	// Only our disposable resources are stopped. Reuse the same Docker ID
	// and systemd unit name so that the original watches can recover.
	run("systemctl", "--user", "stop", name+".service")
	run("docker", "stop", "--time", "1", name)
	for range 3 {
		if err = c.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if f.n("SELECT count(*) FROM alarms WHERE category='service_down' AND resolved IS NULL") != 1 ||
		f.n("SELECT count(*) FROM alarms WHERE category='container_down' AND resolved IS NULL") != 1 {
		t.Fatal("expected a service and a container outage")
	}
	run("systemd-run", "--user", "--collect", "--unit="+name, "/bin/sleep", "45")
	run("docker", "start", name)
	if err = c.Once(ctx); err != nil {
		t.Fatal(err)
	}
	recovered := f.n("SELECT count(*) FROM alarms WHERE category!='log' AND resolution='recovered'")
	probes := f.n("SELECT count(*) FROM alarms WHERE category='log' AND resolved IS NULL AND message='ERROR logscope-probe' AND occurrences=2")
	if recovered != 2 || probes != 2 {
		var states string
		if err = f.s.db.QueryRow("SELECT group_concat(kind||':'||state||' present='||present) FROM sources WHERE tracked=1").Scan(&states); err != nil {
			t.Fatal(err)
		}
		t.Fatalf("outages must recover separately from log alarms, recoveries=%d, probes=%d, %s", recovered, probes, states)
	}
	t.Log("systemd + Docker: two outages, two recoveries, existing log alarms preserved")
	if events := f.deliver(2); events[0].Category != "container_down" || events[1].Category != "container_down" || events[1].Event != "recovered" {
		t.Fatal("only container health should be routed", events)
	}
}

// Verify actual Compose labels, a changed physical ID and startup log capture.
// No existing service or project is selected. Both the server and DB are private.
func TestDockerReplacementPilot(t *testing.T) {
	if os.Getenv("LOGSCOPE_PILOT") != "1" {
		t.Skip("set LOGSCOPE_PILOT=1 to run the isolated Compose pilot")
	}
	dir := t.TempDir()
	project := fmt.Sprintf("logscope-replace-%d", time.Now().UnixNano())
	image := os.Getenv("LOGSCOPE_TEST_IMAGE")
	if image == "" {
		image = "postgres:16-alpine"
	}
	file := filepath.Join(dir, "compose.yml")
	compose := func(args ...string) error {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "docker", append([]string{"--host=unix:///var/run/docker.sock", "compose", "-p", project, "-f", file}, args...)...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("docker compose: %s (%w)", out, err)
		}
		return nil
	}
	up := func(script string) {
		t.Helper()
		content := fmt.Sprintf(`services:
  worker:
    image: %q
    pull_policy: never
    read_only: true
    network_mode: none
    cap_drop: [ALL]
    security_opt: ["no-new-privileges:true"]
    stop_grace_period: 1s
    entrypoint: ["/bin/sh", "-c", %q]
`, image, script)
		if err := os.WriteFile(file, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
		if err := compose("up", "-d", "--no-build", "--force-recreate"); err != nil {
			t.Fatal(err)
		}
	}
	f := start(t, filepath.Join(dir, "probe.db"))
	f.login()
	c, err := collector.New(f.h.URL, f.register(project), collector.Local{User: true})
	if err != nil {
		t.Fatal(err)
	}
	sync := func() {
		t.Helper()
		if err := c.Once(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		if err := compose("down", "--volumes", "--timeout", "1"); err != nil {
			t.Error(err)
		}
	}()
	up("sleep 3; echo 'ERROR before-recreate'; sleep 60")
	sync()
	var id int64
	var key string
	if err = f.s.db.QueryRow(`SELECT s.id,s.key FROM sources s JOIN docker_tracking d ON s.id=d.source_id
 WHERE d.project=? AND d.service='worker' AND d.one_off=0`, project).Scan(&id, &key); err != nil {
		t.Fatal(err)
	}
	f.call("PATCH", fmt.Sprintf("sources/%d", id), object{"tracked": true}, "", 200, nil)
	f.route("webhook", routingRule{Scope: "source", AgentID: 1, SourceID: id, Types: []string{"error"}})
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/test"}, "", 200, nil)
	time.Sleep(6 * time.Second)
	sync()
	if f.n("SELECT count(*) FROM logs WHERE message='ERROR before-recreate'") != 1 {
		t.Fatal("original log missing")
	}
	up("echo 'ERROR after-recreate'; sleep 60")
	time.Sleep(3 * time.Second)
	sync()
	sync()
	var next string
	if err = f.s.db.QueryRow(`SELECT s.key FROM sources s JOIN docker_replacements r ON s.id=r.source_id
 WHERE s.id=? AND s.present=1 AND s.tracked=1 AND r.old_key=? AND r.new_key=s.key AND r.method='compose'`, id, key).Scan(&next); err != nil {
		t.Fatal(err)
	}
	if next == key || f.n("SELECT count(*) FROM docker_replacements") != 1 ||
		f.n("SELECT count(*) FROM logs WHERE message='ERROR after-recreate'") != 1 ||
		f.n("SELECT count(DISTINCT source_id) FROM logs") != 1 || f.n("SELECT count(*) FROM alarms WHERE category='log'") != 2 ||
		f.n("SELECT count(*) FROM alarms WHERE category='container_down'") != 0 {
		t.Fatal("unexpected Compose history or alarms")
	}
	f.deliver(2)
	t.Log("Compose force-recreate: changed ID, one watch, both logs and alerts routed, no false outage")
}

// Run the real dispatcher across both wall-clock boundaries. Only the
// transport is replaced, so this test cannot contact a notification service.
func TestMaintenanceWindowPilot(t *testing.T) {
	if os.Getenv("LOGSCOPE_PILOT") != "1" {
		t.Skip("set LOGSCOPE_PILOT=1 for the one-minute maintenance pilot")
	}
	f := start(t, filepath.Join(t.TempDir(), "window.db"))
	at := now() - minute
	key := watchForTest(t, f, at)
	f.call("PUT", "notifications/webhook", notify.Config{Enabled: true, URL: "https://example.org/test"}, "", 200, nil)
	sink := &fixtureSender{}
	f.s.sender = sink
	start := now() + 1500
	input := windowRequest(1, 0, start)
	input["durationMinutes"] = 1
	var plan maintenanceWindow
	f.call("POST", windowsPath, input, "", 200, &plan)
	if plan.Ends != start+minute {
		t.Fatal(plan)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 75*time.Second)
	done := make(chan struct{})
	go func() { defer close(done); f.s.RunNotifications(ctx) }()
	defer func() { cancel(); <-done }()
	time.Sleep(time.Until(time.UnixMilli(start + 100)))
	f.call("POST", "agent/batch", model.Batch{SourceID: 1, From: at, To: at + 2, Events: []model.Event{
		{UID: "a", At: at, Message: "ERROR pilot"},
		{UID: "b", At: at + 1, Message: "ERROR pilot"},
	}}, key, 200, nil)
	for f.n("SELECT count(*) FROM deliveries WHERE state='sent'") == 0 {
		if ctx.Err() != nil {
			t.Fatal("notification did not resume")
		}
		time.Sleep(250 * time.Millisecond)
	}
	var finished int64
	if err := f.s.db.QueryRow("SELECT finished FROM deliveries WHERE state='sent'").Scan(&finished); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
	if finished < plan.Ends || len(sink.events) != 1 || sink.events[0].Count != 2 || sink.events[0].Event != "opened" {
		t.Fatal("unexpected maintenance delivery", finished, plan, sink.events)
	}
	t.Logf("One opening with both occurrences delivered %d ms after scheduled end", finished-plan.Ends)
}

// Exercise real journal and Docker readers with an interrupted HTTP path.
// Only this test's short-lived unit and container are selected and removed.
func TestQueuePilot(t *testing.T) {
	if os.Getenv("LOGSCOPE_PILOT") != "1" {
		t.Skip("set LOGSCOPE_PILOT=1 for the isolated queue pilot")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
	defer cancel()
	run := func(program string, args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, program, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %s (%v)", program, out, err)
		}
		return strings.TrimSpace(string(out))
	}
	image := os.Getenv("LOGSCOPE_TEST_IMAGE")
	if image == "" {
		image = "postgres:16-alpine"
	}
	name := fmt.Sprintf("logscope-spool-%d", time.Now().UnixNano())
	dir := t.TempDir()
	f := start(t, filepath.Join(dir, "api.db"))
	f.login()
	key := f.register(name)
	link := f.queueLink()
	c := link.client(t, filepath.Join(dir, "queue"), key, collector.Local{User: true})
	id := run("docker", "run", "--pull=never", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "-d", "--name", name, "--entrypoint", "/bin/sh", image, "-c", "sleep 60")
	defer exec.Command("docker", "rm", "-fv", id).Run()
	run("systemd-run", "--user", "--collect", "--description=Logscope spool pilot", "--unit="+name, "/bin/sh", "-c",
		`for i in 1 2; do while [ ! -e "$1/$i" ]; do sleep 0.05; done; echo "ERROR spool-journal-$i"; done; sleep 40`, "pilot", dir)
	defer exec.Command("systemctl", "--user", "stop", name+".service").Run()
	cycle(t, c, false)
	var sources []struct {
		ID   int
		Name string
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &sources)
	for _, s := range sources {
		if s.Name == name || s.Name == name+".service" {
			f.call("PATCH", fmt.Sprintf("sources/%d", s.ID), object{"tracked": true}, "", 200, nil)
		}
	}
	if f.n("SELECT count(*) FROM sources WHERE tracked=1") != 2 {
		t.Fatal("isolated sources missing")
	}
	cycle(t, c, false)
	link.status.Store(503)
	for i := 1; i <= 2; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprint(i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
		run("docker", "exec", id, "/bin/sh", "-c", fmt.Sprintf("echo 'ERROR spool-docker-%d' > /proc/1/fd/1", i))
		time.Sleep(3200 * time.Millisecond)
		cycle(t, c, true)
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		c = link.client(t, filepath.Join(dir, "queue"), key, collector.Local{User: true})
	}
	if f.n("SELECT count(*) FROM logs") != 0 {
		t.Fatal("unexpected early delivery")
	}
	run("docker", "rm", "-fv", id)
	run("systemctl", "--user", "stop", name+".service")
	link.status.Store(0)
	cycle(t, c, false)
	if f.n("SELECT count(*) FROM logs WHERE message LIKE 'ERROR spool-journal-%'") != 2 || f.n("SELECT count(*) FROM logs WHERE message LIKE 'ERROR spool-docker-%'") != 2 {
		t.Fatal("lost or duplicate records after removal")
	}
	cycle(t, c, false)
	if f.queueStatus().Batches != 0 {
		t.Fatal("queue did not drain")
	}
	t.Log("systemd + Docker: 4 records delivered exactly once after two offline restarts and container removal")
}
