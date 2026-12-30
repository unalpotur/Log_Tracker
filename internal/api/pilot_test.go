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
	script := `sleep 7; echo 'INFO logscope-probe'; echo 'ERROR logscope-probe' >&2; echo 'ERROR logscope-probe' >&2; sleep 45`
	f := start(t, filepath.Join(t.TempDir(), "pilot.db"))
	f.login()
	key := f.register(name)
	run("docker", "run", "--pull=never", "--rm", "--network=none", "--read-only", "--cap-drop=ALL", "--security-opt=no-new-privileges", "-d", "--name", name, "--entrypoint", "/bin/sh", image, "-c", script)
	defer exec.Command("docker", "rm", "-f", name).Run()
	run("systemd-run", "--user", "--collect", "--unit="+name, "/bin/sh", "-c", script)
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
	enabled := 0
	for _, s := range sources {
		if s.Name == name || s.Name == name+".service" {
			f.call("PATCH", fmt.Sprintf("sources/%d", s.ID), object{"tracked": true}, "", 200, nil)
			enabled++
		}
	}
	if enabled != 2 {
		t.Fatalf("expected two discovered test sources, got %d", enabled)
	}
	time.Sleep(10 * time.Second)
	for range 2 {
		if err = c.Once(ctx); err != nil {
			t.Fatal(err)
		}
	}
	f.call("GET", "agents/1/sources", nil, "", 200, &sources)
	for _, s := range sources {
		if strings.HasPrefix(s.Name, name) && s.Issue != "" {
			t.Errorf("%s: %s", s.Kind, s.Issue)
		}
	}
	var logs struct {
		Rows []struct{ Kind, Level, Message string }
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
}
