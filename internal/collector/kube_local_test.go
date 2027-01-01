package collector

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNamespaceLocalUsage(t *testing.T) {
	n := &nodeSample{root: t.TempDir(), cpu: map[string]cpuPoint{}, now: time.Now(), processes: processSM([]byte("# gpu pid type sm\n0 17 C 32 0\n1 17 C 41 0\n0 20 C - 0\n0 22 C 90 0")), gpuIssue: "noProcess"}
	var p kubeObject
	p.Metadata.UID = "12345678-aaaa-bbbb-cccc-123456789012"
	p.Metadata.Name = "face"
	id := strings.Repeat("a", 64)
	path := filepath.Join(n.root, "kubepods.slice/kubepods-burstable.slice/kubepods-burstable-pod12345678_aaaa_bbbb_cccc_123456789012.slice", "cri-containerd-"+id+".scope")
	if err := os.MkdirAll(path, 0700); err != nil {
		t.Fatal(err)
	}
	put := func(file, value string) {
		if err := os.WriteFile(filepath.Join(path, file), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put("cpu.stat", "usage_usec 10000\n")
	put("memory.current", "1048576\n")
	put("cgroup.procs", "17\n20\n")
	st := kubeStatus{Name: "engine", ContainerID: "containerd://" + id}
	st.State.Running = &struct{}{}
	p.Status.ContainerStatuses = []kubeStatus{st}
	u := kubeUsage{metricsIssue: "unavailable", gpuIssue: "disabled"}
	u.addLocal(n, p)
	v := u.forNames([]string{"face"}, "engine")
	if v.CPU != nil || v.MetricsIssue != "warming" || !v.Local || *v.Memory != 1048576 || !v.ProcessGPU || *v.GPU != 41 {
		t.Fatal(v)
	}
	n.now = n.now.Add(2 * time.Second)
	put("cpu.stat", "usage_usec 1010000\n")
	u.addLocal(n, p)
	for _, target := range []string{"", "engine"} {
		v = u.forNames([]string{"face"}, target)
		if v.CPU == nil || *v.CPU != 500 || *v.GPU != 41 || v.At != n.now.UnixMilli() || v.MetricsIssue != "" {
			t.Fatal(v)
		}
	}
	if u.forNames([]string{"other"}, "engine").Memory != nil {
		t.Fatal("cross pod")
	}
	if u.forNames([]string{"face", "other"}, "").GPU != nil {
		t.Fatal("partial workload")
	}
	if n.container("../escape", st) != nil {
		t.Fatal("unchecked UID")
	}
	st.Name = "other"
	st.ContainerID = "containerd://" + strings.Repeat("b", 64)
	p.Status.ContainerStatuses = append(p.Status.ContainerStatuses, st)
	u.addLocal(n, p)
	if u.forNames([]string{"face"}, "").CPU != nil || u.forNames([]string{"face"}, "other").GPU != nil {
		t.Fatal("cross container")
	}
	u.metricsIssue = "forbidden"
	if u.forNames([]string{"face"}, "engine").Memory != nil {
		t.Fatal("explicit denial")
	}
}
