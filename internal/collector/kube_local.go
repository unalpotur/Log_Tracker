package collector

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"logscope/internal/model"
)

type cpuPoint struct {
	used uint64
	at   time.Time
}
type nodeSample struct {
	root      string
	now       time.Time
	cpu       map[string]cpuPoint
	processes map[int]float64
	gpuIssue  string
}

func processSM(out []byte) map[int]float64 {
	samples := map[int]float64{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || fields[0] == "#" {
			continue
		}
		pid, err := strconv.Atoi(fields[1])
		pct, e := strconv.Atoi(fields[3])
		if err == nil && pid > 0 && e == nil && pct >= 0 && pct <= 100 {
			samples[pid] = max(samples[pid], float64(pct))
		}
	}
	return samples
}

func (k *KubeReader) sampleNode(ctx context.Context) {
	k.local = nil
	if k.host == nil || k.config.ClusterOnly {
		return
	}
	root := "/sys/fs/cgroup"
	if _, err := os.Stat(root + "/kubepods.slice"); err != nil {
		return
	}
	if k.points == nil {
		k.points = map[string]cpuPoint{}
	}
	t := time.Now()
	for id, point := range k.points {
		if t.Sub(point.at) > 3*time.Minute {
			delete(k.points, id)
		}
	}
	n := &nodeSample{root: root, cpu: k.points, now: t, gpuIssue: "disabled"}
	k.local = n
	if _, err := os.Stat("/dev/nvidiactl"); err != nil {
		return
	}
	sub, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
	defer cancel()
	cmd := exec.CommandContext(sub, "nvidia-smi", "pmon", "-s", "u", "-c", "1")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	n.gpuIssue = "unavailable"
	if out, err := cmd.Output(); err == nil {
		n.processes = processSM(out)
		n.gpuIssue = "noProcess"
	}
}

var (
	podUID    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	runtimeID = regexp.MustCompile(`^(containerd|cri-o|docker)://([a-f0-9]{64})$`)
)

func (n *nodeSample) container(uid string, st kubeStatus) *model.Usage {
	match := runtimeID.FindStringSubmatch(st.ContainerID)
	if !podUID.MatchString(uid) || match == nil || st.State.Running == nil {
		return nil
	}
	prefix := map[string]string{"containerd": "cri-containerd", "cri-o": "crio", "docker": "docker"}[match[1]]
	for _, tier := range []string{"", "burstable", "besteffort"} {
		dir := filepath.Join(n.root, "kubepods.slice")
		base := "kubepods"
		if tier != "" {
			base += "-" + tier
			dir = filepath.Join(dir, base+".slice")
		}
		dir = filepath.Join(dir, base+"-pod"+strings.ReplaceAll(uid, "-", "_")+".slice", prefix+"-"+match[2]+".scope")
		cpu, err := os.ReadFile(filepath.Join(dir, "cpu.stat"))
		if err != nil {
			continue
		}
		var usage uint64
		if _, err = fmt.Fscanf(bytes.NewReader(cpu), "usage_usec %d", &usage); err != nil {
			return nil
		}
		ram, err := os.ReadFile(filepath.Join(dir, "memory.current"))
		if err != nil {
			return nil
		}
		memory, err := strconv.ParseInt(strings.TrimSpace(string(ram)), 10, 64)
		if err != nil || memory < 0 {
			return nil
		}
		u := &model.Usage{At: n.now.UnixMilli(), Memory: &memory, Local: true, MetricsIssue: "warming", GPUIssue: n.gpuIssue}
		previous, found := n.cpu[dir]
		n.cpu[dir] = cpuPoint{usage, n.now}
		elapsed := n.now.Sub(previous.at)
		if found && elapsed >= 100*time.Millisecond && elapsed <= 3*time.Minute && usage >= previous.used {
			value := int64(math.Round(float64(usage-previous.used) * 1000 / float64(elapsed.Microseconds())))
			if value >= 0 && value < 1<<40 {
				u.CPU = &value
				u.MetricsIssue = ""
			}
		}
		if len(n.processes) > 0 {
			f, err := os.Open(filepath.Join(dir, "cgroup.procs"))
			if err != nil {
				u.GPUIssue = "forbidden"
				return u
			}
			defer f.Close()
			scanner := bufio.NewScanner(f)
			for scanner.Scan() {
				pid, err := strconv.Atoi(scanner.Text())
				if pct, ok := n.processes[pid]; ok && err == nil && (u.GPU == nil || pct > *u.GPU) {
					value := pct
					u.GPU = &value
					u.ProcessGPU = true
					u.GPUIssue = ""
				}
			}
		}
		return u
	}
	return nil
}

// The cgroup path must contain both the Pod UID and the container runtime ID.
// Never sum a subset of the running containers as a complete Pod measurement.
func (u *kubeUsage) addLocal(n *nodeSample, p kubeObject) {
	if n == nil {
		return
	}
	if u.local == nil {
		u.local = map[string]map[string]*model.Usage{}
	}
	m := p.Metadata
	all := map[string]*model.Usage{}
	complete := true
	for _, group := range [][]kubeStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses, p.Status.EphemeralContainerStatuses} {
		for _, st := range group {
			if st.State.Running == nil {
				continue
			}
			sample := n.container(m.UID, st)
			if sample == nil {
				complete = false
				continue
			}
			all[st.Name] = sample
		}
	}
	if len(all) == 0 {
		return
	}
	u.local[m.Name] = all
	if complete {
		items := make([]*model.Usage, 0, len(all))
		for _, v := range all {
			items = append(items, v)
		}
		all[""] = combineLocal(items)
	}
}

func combineLocal(items []*model.Usage) *model.Usage {
	var cpu, mem int64
	result := &model.Usage{Local: true, GPUIssue: "noProcess"}
	for _, v := range items {
		if v == nil || v.Memory == nil || *v.Memory > math.MaxInt64-mem {
			return nil
		}
		if result.At == 0 || v.At < result.At {
			result.At = v.At
		}
		mem += *v.Memory
		if v.CPU == nil {
			result.MetricsIssue = "warming"
		} else {
			cpu += *v.CPU
		}
		if v.GPU != nil && (result.GPU == nil || *v.GPU > *result.GPU) {
			result.GPU = v.GPU
			result.ProcessGPU = true
			result.GPUIssue = ""
		} else if result.GPU == nil && v.GPUIssue != "noProcess" {
			result.GPUIssue = v.GPUIssue
		}
	}
	if result.MetricsIssue == "" {
		result.CPU = &cpu
	}
	result.Memory = &mem
	return result
}

func (u kubeUsage) forNames(names []string, container string) *model.Usage {
	result := u.apiUsage(names, container)
	if len(names) == 0 || u.local == nil {
		return result
	}
	samples := make([]*model.Usage, 0, len(names))
	for _, name := range names {
		samples = append(samples, u.local[name][container])
	}
	local := combineLocal(samples)
	if local == nil {
		return result
	}
	if (result.MetricsIssue == "unavailable" || result.MetricsIssue == "incomplete") && local.Memory != nil {
		result.Local = true
		result.CPU, result.Memory, result.At, result.MetricsIssue = local.CPU, local.Memory, local.At, local.MetricsIssue
	}
	if result.GPU == nil && result.GPUIssue != "forbidden" && (local.GPU != nil || result.GPUIssue == "disabled") {
		result.GPU, result.GPUIssue, result.ProcessGPU = local.GPU, local.GPUIssue, local.ProcessGPU
	}
	return result
}
