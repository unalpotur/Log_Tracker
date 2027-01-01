package collector

import (
	"context"
	"errors"
	"math"
	"regexp"
	"strconv"
	"time"

	"logscope/internal/model"
)

// Resource metrics come from metrics.k8s.io. An optional Custom Metrics
// adapter may expose a per-Pod and per-Node GPU utilization percentage.
type kubeMetric struct {
	Metadata   kubeMeta
	Timestamp  time.Time
	Usage      map[string]string
	Containers []struct {
		Name  string
		Usage map[string]string
	}
	DescribedObject struct{ Name, Namespace string }
	Value           string
}
type kubeUsage struct {
	local                  map[string]map[string]*model.Usage
	rows                   map[string]kubeMetric
	gpu                    map[string]float64
	metricsIssue, gpuIssue string
}

func metricIssue(err error) string {
	if errors.Is(err, errKubeForbidden) {
		return "forbidden"
	}
	if err != nil {
		return "unavailable"
	}
	return ""
}

func (k *KubeReader) usage(ctx context.Context, ns, plural string) kubeUsage {
	u := kubeUsage{rows: map[string]kubeMetric{}, gpu: map[string]float64{}, gpuIssue: "disabled"}
	base := "/"
	if ns != "" {
		base += "namespaces/" + ns + "/"
	}
	items, err := listKube[kubeMetric](ctx, k, "/apis/metrics.k8s.io/v1beta1"+base+plural)
	u.metricsIssue = metricIssue(err)
	for _, m := range items {
		if m.Metadata.Namespace == ns {
			u.rows[m.Metadata.Name] = m
		}
	}
	if k.config.GPUMetric != "" {
		items, err = listKube[kubeMetric](ctx, k, "/apis/custom.metrics.k8s.io/v1beta1"+base+plural+"/*/"+k.config.GPUMetric)
		u.gpuIssue = metricIssue(err)
		for _, m := range items {
			if v, ok := quantity(m.Value); ok && v <= 100 && m.DescribedObject.Namespace == ns && fresh(m.Timestamp) {
				u.gpu[m.DescribedObject.Name] = v
			}
		}
	}
	return u
}

var quantityPattern = regexp.MustCompile(`^([0-9]+(?:\.[0-9]+)?)([numkKMGTPE]|[KMGTPE]i)?$`)
var scales = map[string]float64{"": 1, "n": 1e-9, "u": 1e-6, "m": 1e-3, "k": 1e3, "K": 1e3, "M": 1e6, "G": 1e9, "T": 1e12, "P": 1e15, "E": 1e18,
	"Ki": 1 << 10, "Mi": 1 << 20, "Gi": 1 << 30, "Ti": 1 << 40, "Pi": 1 << 50, "Ei": 1 << 60}

func quantity(s string) (float64, bool) {
	p := quantityPattern.FindStringSubmatch(s)
	if p == nil {
		return 0, false
	}
	n, err := strconv.ParseFloat(p[1], 64)
	n *= scales[p[2]]
	return n, err == nil && !math.IsInf(n, 0)
}
func fresh(t time.Time) bool { return time.Since(t) < 3*time.Minute && time.Until(t) < time.Minute }

func (u kubeUsage) apiUsage(names []string, container string) *model.Usage {
	result := &model.Usage{MetricsIssue: u.metricsIssue, GPUIssue: u.gpuIssue}
	if len(names) == 0 {
		result.MetricsIssue = "noPods"
		result.GPUIssue = "noPods"
		return result
	}
	// Do not attribute the whole Pod's GPU load to each of its containers.
	if container != "" {
		result.GPUIssue = "disabled"
	}
	var cpu, ram, gpu float64
	for _, name := range names {
		if result.GPUIssue == "" {
			if v, ok := u.gpu[name]; ok {
				gpu = max(gpu, v)
			} else {
				result.GPUIssue = "incomplete"
			}
		}
		if result.MetricsIssue != "" {
			continue
		}
		m, ok := u.rows[name]
		if !ok || !fresh(m.Timestamp) {
			result.MetricsIssue = "incomplete"
			continue
		}
		if result.At == 0 || result.At > m.Timestamp.UnixMilli() {
			result.At = m.Timestamp.UnixMilli()
		}
		var samples []map[string]string
		if m.Usage != nil && container == "" {
			samples = append(samples, m.Usage)
		}
		for _, c := range m.Containers {
			if container == "" || c.Name == container {
				samples = append(samples, c.Usage)
			}
		}
		if len(samples) == 0 {
			result.MetricsIssue = "incomplete"
		}
		for _, s := range samples {
			v, valid := quantity(s["cpu"])
			b, memOK := quantity(s["memory"])
			if !valid || !memOK || v > 1e9 || b > 1<<60 {
				result.MetricsIssue = "incomplete"
				break
			}
			cpu += v * 1000
			ram += b
		}
	}
	if result.MetricsIssue == "" && ram < math.MaxInt64 {
		c, b := int64(math.Round(cpu)), int64(ram)
		result.CPU = &c
		result.Memory = &b
	}
	if result.GPUIssue == "" {
		result.GPU = &gpu
	}
	return result
}
