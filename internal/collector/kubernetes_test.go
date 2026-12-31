package collector

import (
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"logscope/internal/model"
)

func kubeTestConfig(t *testing.T, handler http.HandlerFunc) KubeConfig {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.crt")
	token := filepath.Join(dir, "token")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("read-only"), 0600); err != nil {
		t.Fatal(err)
	}
	return KubeConfig{Cluster: "west", Server: server.URL, TokenFile: token, CAFile: ca, Namespaces: []string{"vision"}, Nodes: true, GPUMetric: "gpu_percent"}
}
func TestKubernetesTLSInventoryAndLogOrigin(t *testing.T) {
	var swapped atomic.Bool
	var previous, current atomic.Int32
	var rotated atomic.Bool
	stamp := time.Now().Truncate(time.Millisecond)
	timestamp := stamp.UTC().Format(time.RFC3339Nano)
	pod := func(uid string) string {
		return fmt.Sprintf(`{"metadata":{"name":"engine-0","namespace":"vision","uid":%q,"ownerReferences":[{"controller":true,"kind":"ReplicaSet","name":"rs","uid":"rs1"}]},
    "spec":{"nodeName":"node-1","containers":[{"name":"engine","env":[{"name":"TOKEN","value":"private-secret"}]}]},
    "status":{"phase":"Running","containerStatuses":[{"name":"engine","ready":true,"restartCount":16,"state":{"running":{}},"lastState":{"terminated":{"reason":"OOMKilled","finishedAt":%q}}}]}}`, uid, timestamp)
	}
	cfg := kubeTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
		token := "read-only"
		if rotated.Load() {
			token = "updated"
		}
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("method or token")
			w.WriteHeader(403)
			return
		}
		var data string
		switch r.URL.Path {
		case "/api/v1/nodes":
			data = `{"metadata":{"name":"node-1","uid":"n1"},"status":{"conditions":[{"type":"Ready","status":"False"}]}}`
		case "/apis/apps/v1/namespaces/vision/deployments":
			if r.URL.Query().Get("continue") == "" {
				fmt.Fprint(w, `{"items":[],"metadata":{"continue":"page two"}}`)
				return
			}
			data = `{"metadata":{"name":"engine","namespace":"vision","uid":"d1"},"spec":{"replicas":2},"status":{"readyReplicas":1}}`
		case "/apis/apps/v1/namespaces/vision/daemonsets":
			data = `{"metadata":{"name":"daemon","namespace":"vision","uid":"ds"},"status":{"desiredNumberScheduled":1,"numberReady":1}}`
		case "/apis/apps/v1/namespaces/vision/statefulsets":
			data = `{"metadata":{"name":"state","namespace":"vision","uid":"ss"},"spec":{"replicas":0}}`
		case "/apis/apps/v1/namespaces/vision/replicasets":
			data = `{"metadata":{"name":"rs","namespace":"vision","uid":"rs1","ownerReferences":[{"controller":true,"kind":"Deployment","name":"engine","uid":"d1"}]}}`
		case "/api/v1/namespaces/vision/pods":
			data = pod("one")
			if swapped.Load() {
				data = pod("two")
			}
			data += "," + strings.Replace(pod("forbidden"), "vision", "elsewhere", 1)
		case "/api/v1/namespaces/vision/pods/engine-0":
			id := "one"
			if swapped.Load() {
				id = "two"
			}
			fmt.Fprint(w, pod(id))
			return
		case "/api/v1/namespaces/vision/pods/engine-0/log":
			q := r.URL.Query()
			status := current.Load()
			if q.Get("previous") == "true" {
				status = previous.Load()
			}
			if status != 0 {
				w.WriteHeader(int(status))
				return
			}
			if q.Get("container") != "engine" || q.Get("timestamps") != "true" || q.Get("sinceTime") == "" {
				t.Error(q)
			}
			fmt.Fprintf(w, "%s outside\n%s hello\n%s hello\n", stamp.Add(-time.Second).Format(time.RFC3339Nano), timestamp, timestamp)
			return
		case "/api/v1/namespaces/vision/events":
			data = fmt.Sprintf(`{"metadata":{"uid":"e1","namespace":"vision"},"type":"Warning","reason":"BackOff","message":"probe","eventTime":%q,"involvedObject":{"kind":"Pod","namespace":"vision","uid":"one","fieldPath":"spec.containers{engine}"}}`, timestamp)
		case "/apis/metrics.k8s.io/v1beta1/namespaces/vision/pods":
			data = fmt.Sprintf(`{"metadata":{"name":"engine-0","namespace":"vision"},"timestamp":%q,"containers":[{"name":"engine","usage":{"cpu":"503000000n","memory":"64Mi"}}]}`, timestamp)
		case "/apis/custom.metrics.k8s.io/v1beta1/namespaces/vision/pods/*/gpu_percent":
			data = fmt.Sprintf(`{"describedObject":{"name":"engine-0","namespace":"vision"},"timestamp":%q,"value":"75250m"}`, timestamp)
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			w.WriteHeader(403)
			return
		case "/apis/custom.metrics.k8s.io/v1beta1/nodes/*/gpu_percent":
			w.WriteHeader(404)
			return
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(403)
			return
		}
		fmt.Fprintf(w, `{"items":[%s]}`, data)
	})
	k, err := NewKubernetes(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	inv := k.Discover(t.Context())
	raw, _ := json.Marshal(inv)
	if len(inv.Sources) != 6 || inv.Cluster.Issue != "" || strings.Contains(string(raw), "private-secret") || strings.Contains(string(raw), "elsewhere") {
		t.Fatal("invalid inventory", len(inv.Sources), inv.Cluster.Issue)
	}
	byKind := map[string]model.Source{}
	for _, src := range inv.Sources {
		if !src.Kube.Valid() {
			t.Fatal(src)
		}
		byKind[src.Kube.Kind] = src
	}
	n := byKind["Node"].Kube
	if !slices.Contains(n.Issues, "NodeNotReady") || n.Usage.CPU != nil || n.Usage.MetricsIssue != "forbidden" || n.Usage.GPU != nil || n.Usage.GPUIssue != "unavailable" {
		t.Fatal(n)
	}
	d := byKind["Deployment"].Kube
	if !slices.Contains(d.Issues, "OOMKilled") || !slices.Contains(d.Issues, "ReplicaUnavailable") || d.RecentRestarts != 0 || *d.Usage.GPU != 75.25 || *d.Usage.Memory != 64<<20 || *d.Usage.CPU != 503 {
		t.Fatal(d)
	}
	rotated.Store(true)
	if err = os.WriteFile(cfg.TokenFile, []byte("updated"), 0600); err != nil {
		t.Fatal(err)
	}
	read := func(s model.Source) ([]model.Event, error) {
		var events []model.Event
		err := k.Read(t.Context(), model.Watch{Key: s.Key, Kind: s.Kind, From: stamp.UnixMilli()}, stamp.UnixMilli()+1, func(e model.Event) error { events = append(events, e); return nil })
		return events, err
	}
	for _, kind := range []string{"Deployment", "Pod", "Container"} {
		s := byKind[kind]
		events, err := read(s)
		if err != nil || len(events) != 5 || !events[0].Kube.Event {
			t.Fatal(kind, len(events), err)
		}
		unique := map[string]bool{}
		for _, e := range events {
			if !e.Kube.Matches(*s.Kube) || unique[e.UID] || e.Kube.PodUID != "one" {
				t.Fatal(e)
			}
			unique[e.UID] = true
		}
	}
	for _, status := range []int32{400, 404} {
		previous.Store(status)
		if events, err := read(byKind["Deployment"]); err != nil || len(events) != 3 {
			t.Fatal("missing old generation blocked current logs", status, err, len(events))
		}
		current.Store(status)
		if _, err := read(byKind["Pod"]); err == nil {
			t.Fatal("ignored failed current stream")
		}
		current.Store(0)
	}
	previous.Store(403)
	if _, err := read(byKind["Pod"]); err == nil {
		t.Fatal("ignored previous stream permission failure")
	}
	previous.Store(0)
	swapped.Store(true)
	if events, err := read(byKind["Pod"]); err == nil || len(events) > 1 {
		t.Fatal("crossed Pod generations")
	}
	next := k.Discover(t.Context())
	for _, s := range next.Sources {
		if s.Kube.Kind == "Pod" && s.Key == byKind["Pod"].Key || s.Kube.Kind == "Deployment" && s.Key != d.Key() {
			t.Fatal("unstable identity", s)
		}
	}
	if _, err = read(byKind["Pod"]); err == nil {
		t.Fatal("old Pod selection moved to new UID")
	}
	events, err := read(byKind["Deployment"])
	if err != nil || len(events) != 4 || events[0].Kube.PodUID != "two" {
		t.Fatal("workload did not follow replacement")
	}
}

func TestKubernetesScopeAndRate(t *testing.T) {
	cfg := kubeTestConfig(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, "private-message")
	})
	k, err := NewKubernetes(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	inv := k.Discover(t.Context())
	if len(inv.Sources) != 0 || len(inv.Cluster.Namespaces) != 0 || !strings.Contains(inv.Cluster.Issue, "yetkisi yok") || strings.Contains(inv.Cluster.Issue, "private-") {
		t.Fatal(inv)
	}
	for _, bad := range []string{"../default", "*", "", "a/b", "ns?x"} {
		cfg.Namespaces = []string{bad}
		if _, err = NewKubernetes(cfg, nil); err == nil {
			t.Fatal("invalid namespace", bad)
		}
	}
	cfg.Server = "http://example.org"
	cfg.Namespaces = []string{"vision"}
	if _, err = NewKubernetes(cfg, nil); err == nil {
		t.Fatal("insecure transport")
	}
	start := time.Now()
	for i, s := range []struct{ sec, count, recent int }{{0, 20, 0}, {1, 21, 1}, {10, 24, 4}, {302, 24, 3}, {311, 25, 1}, {312, 2, 0}} {
		if got := k.recentRestarts("p/c", s.count, start.Add(time.Duration(s.sec)*time.Second)); got != s.recent {
			t.Fatal(i, got)
		}
	}
	usage := kubeUsage{rows: map[string]kubeMetric{"p": {Usage: map[string]string{"cpu": "1", "memory": "0"}, Timestamp: start}}, gpu: map[string]float64{"p": 70}}
	if v := usage.forNames([]string{"p", "q"}, ""); v.CPU != nil || v.Memory != nil || v.GPU != nil || v.MetricsIssue != "incomplete" {
		t.Fatal(v)
	}
	r := model.KubeResource{Cluster: "a", Kind: "Deployment", UID: "uid", Name: "app", Namespace: "one"}
	alt := r
	alt.Cluster = "b"
	third := r
	third.Namespace = "two"
	if r.Key() == alt.Key() || r.Key() == third.Key() {
		t.Fatal("scope collision")
	}
}
