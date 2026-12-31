package api

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"logscope/internal/collector"
	"logscope/internal/notify"
)

// The operator changes only the disposable workload. This test has no
// Kubernetes write credentials. Its API, database and sender are all local.
func TestKubernetesPilot(t *testing.T) {
	config, dir := os.Getenv("LOGSCOPE_KUBE_PILOT_CONFIG"), os.Getenv("LOGSCOPE_KUBE_PILOT_DIR")
	if config == "" || dir == "" {
		t.Skip("requires a dedicated pilot namespace and step directory")
	}
	reader, err := collector.OpenKubernetes(config, nil)
	if err != nil {
		t.Fatal(err)
	}
	f := start(t, filepath.Join(t.TempDir(), "pilot.db"))
	f.login()
	key := f.register("kube-pilot")
	f.call("PUT", "notifications/webhook", notify.Config{URL: "https://example.org", Enabled: true}, "", 200, nil)
	link := f.queueLink()
	c := link.client(t, t.TempDir(), key, reader)
	cycle(t, c, false)
	id := f.n("SELECT coalesce(max(id),0) FROM sources WHERE name LIKE '%/Deployment/face-engine-probe'")
	if id == 0 {
		t.Fatal("pilot deployment missing")
	}
	source := fmt.Sprintf("sources/%d", id)
	f.call("PATCH", source, object{"tracked": true}, "", 200, nil)
	f.call("PATCH", source, object{"kubePolicy": kubePolicy{Delay: 3, Restarts: 4}}, "", 200, nil)
	cycle(t, c, false)
	step := func(name string) []string {
		t.Helper()
		t.Log("waiting for", name)
		if err := os.WriteFile(filepath.Join(dir, name+".ready"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		for deadline := time.Now().Add(2 * time.Minute); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
			data, err := os.ReadFile(filepath.Join(dir, name+".done"))
			if err == nil {
				return strings.Fields(string(data))
			}
			if !os.IsNotExist(err) {
				t.Fatal(err)
			}
		}
		t.Fatal("operator step timed out")
		return nil
	}
	expected := 0
	for i, name := range []string{"initial", "scaled", "replaced"} {
		markers := step(name)
		if len(markers) != []int{2, 3, 3}[i] {
			t.Fatalf("source marker count for %s: %d", name, len(markers))
		}
		expected += len(markers)
		time.Sleep(3 * time.Second)
		if i == 1 {
			link.status.Store(503)
			cycle(t, c, true)
			link.status.Store(0)
		}
		cycle(t, c, false)
		cycle(t, c, false)
		for _, m := range markers {
			var count int
			err = f.s.db.QueryRow(`SELECT count(*) FROM logs l JOIN kube_records k ON l.id=k.log_id
            WHERE source_id=? AND message=? AND json_extract(origin,'$.container')='engine'
            AND json_extract(origin,'$.workload')='face-engine-probe' AND event=0`, id, m).Scan(&count)
			if err != nil || count != 1 {
				t.Fatalf("%s received %d times: %v", m, count, err)
			}
		}
		if f.n("SELECT count(*) FROM kube_records WHERE event=0") != expected {
			t.Fatal("unexpected extra logs")
		}
		t.Logf("%s: %d/%d unique probes archived", name, expected, expected)
	}
	if f.n("SELECT count(DISTINCT json_extract(origin,'$.podUid')) FROM kube_records WHERE event=0") != 4 {
		t.Fatal("replacement pod not followed")
	}
	step("fault")
	cycle(t, c, false)
	time.Sleep(4 * time.Second)
	cycle(t, c, false)
	e := f.deliver(1)[0]
	if e.Event != "opened" || e.Category != "kubernetes" || f.n("SELECT count(*) FROM alarms WHERE message LIKE 'ReplicaUnavailable%' AND resolved IS NULL") != 1 {
		t.Fatal(e)
	}
	t.Log("received replica alarm")
	step("recover")
	cycle(t, c, false)
	e = f.deliver(1)[0]
	if e.Event != "recovered" || f.n("SELECT count(*) FROM alarms WHERE resolved IS NULL") != 0 {
		t.Fatal(e)
	}
	if f.n(fmt.Sprintf("SELECT count(*) FROM kube_sources WHERE source_id=%d AND delay_seconds=3 AND restart_limit=4", id)) != 1 {
		t.Fatal("lost policy")
	}
	if n := f.n("SELECT count(*) FROM kube_records WHERE event=1"); n == 0 {
		t.Fatal("missing Kubernetes Events")
	} else {
		t.Logf("received recovery and %d Kubernetes Events", n)
	}
}
