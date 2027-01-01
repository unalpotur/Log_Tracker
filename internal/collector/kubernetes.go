package collector

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"logscope/internal/model"
)

// One Kubernetes API identity per agent. Independent agents may use different
// clusters or namespace grants without exposing cluster credentials to the center.
type KubeConfig struct {
	Cluster     string   `json:"cluster"`
	Server      string   `json:"server"`
	CAFile      string   `json:"caFile"`
	TokenFile   string   `json:"tokenFile"`
	Namespaces  []string `json:"namespaces"`
	Nodes       bool     `json:"nodes"`
	GPUMetric   string   `json:"gpuMetric,omitempty"`
	ClusterOnly bool     `json:"clusterOnly,omitempty"`
}

type KubeReader struct {
	points   map[string]cpuPoint
	local    *nodeSample
	config   KubeConfig
	client   *http.Client
	host     SourceReader
	restarts map[string]*restartHistory
	targets  map[string]*kubeTarget
}

func OpenKubernetes(path string, host SourceReader) (*KubeReader, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg KubeConfig
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if dec.Decode(&cfg) != nil || dec.Decode(new(any)) != io.EOF {
		return nil, errors.New("Kubernetes ayar dosyası geçersiz")
	}
	return NewKubernetes(cfg, host)
}

func NewKubernetes(cfg KubeConfig, host SourceReader) (*KubeReader, error) {
	u, err := url.Parse(cfg.Server)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") ||
		!model.KubeName(cfg.Cluster) || len(cfg.Cluster) > 63 || !filepath.IsAbs(cfg.TokenFile) || !filepath.IsAbs(cfg.CAFile) ||
		len(cfg.Namespaces) == 0 || len(cfg.Namespaces) > 100 || cfg.GPUMetric != "" && !regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,127}$`).MatchString(cfg.GPUMetric) {
		return nil, errors.New("Kubernetes sunucusu, küme adı, namespace veya erişim dosyası geçersiz")
	}
	for i, ns := range cfg.Namespaces {
		if !model.KubeName(ns) || len(ns) > 63 || strings.Contains(ns, ".") || slices.Contains(cfg.Namespaces[:i], ns) {
			return nil, errors.New("geçersiz veya yinelenen namespace")
		}
	}
	roots := x509.NewCertPool()
	data, err := os.ReadFile(cfg.CAFile)
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("Kubernetes CA sertifikası okunamadı")
	}
	cfg.Server = strings.TrimSuffix(cfg.Server, "/")
	if cfg.ClusterOnly {
		host = nil
	}
	return &KubeReader{config: cfg, host: host, client: &http.Client{
		Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, IdleConnTimeout: 30 * time.Second},
		Timeout:   15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func (k *KubeReader) ClusterOnly() bool { return k.host == nil }

var errKubeForbidden = errors.New("Kubernetes okuma yetkisi yok")
var errKubeBadRequest = errors.New("Kubernetes HTTP 400")
var errKubeNotFound = errors.New("Kubernetes kaynağı bulunamadı")

// Read the projected service-account token anew on each call. Never forward a
// redirect or include an API response, URL or bearer token in inventory errors.
func (k *KubeReader) get(ctx context.Context, path string, q url.Values) (io.ReadCloser, error) {
	token, err := os.ReadFile(k.config.TokenFile)
	if err != nil || len(token) > 32768 || len(strings.TrimSpace(string(token))) == 0 {
		return nil, errors.New("Kubernetes erişim dosyası okunamadı")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.config.Server+path+"?"+q.Encode(), nil)
	if err != nil {
		return nil, errors.New("Kubernetes sorgusu oluşturulamadı")
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	res, err := k.client.Do(req)
	if err != nil {
		return nil, errors.New("Kubernetes API bağlantısını ve CA sertifikasını kontrol edin")
	}
	if res.StatusCode == 200 {
		return res.Body, nil
	}
	res.Body.Close()
	switch res.StatusCode {
	case 400:
		return nil, errKubeBadRequest
	case 401, 403:
		return nil, errKubeForbidden
	case 404:
		return nil, errKubeNotFound
	}
	return nil, fmt.Errorf("Kubernetes HTTP %d", res.StatusCode)
}

// Compact projections intentionally exclude secrets, environment variables,
// annotations and Pod command lines from the persisted inventory.
type kubeOwner struct {
	Kind, Name, UID string
	Controller      bool
}
type kubeMeta struct {
	Name, Namespace, UID string
	CreationTimestamp    time.Time
	OwnerReferences      []kubeOwner
}
type kubeContainerState struct {
	Waiting    *struct{ Reason string }
	Terminated *struct {
		Reason     string
		FinishedAt time.Time
	}
	Running *struct{}
}
type kubeStatus struct {
	ContainerID      string
	Name             string
	Ready            bool
	RestartCount     int
	State, LastState kubeContainerState
}
type kubeObject struct {
	Metadata kubeMeta
	Spec     struct {
		NodeName                                        string
		Replicas                                        *int
		Containers, InitContainers, EphemeralContainers []struct{ Name string }
	}
	Status struct {
		Phase                                                                string
		ReadyReplicas, DesiredNumberScheduled, NumberReady                   int
		Conditions                                                           []struct{ Type, Status string }
		ContainerStatuses, InitContainerStatuses, EphemeralContainerStatuses []kubeStatus
	}
	InvolvedObject           struct{ UID, Name, Kind, FieldPath, Namespace string }
	Reason, Message, Type    string
	Count                    int
	LastTimestamp, EventTime time.Time
	Series                   *struct {
		LastObservedTime time.Time
		Count            int
	}
}

func listKube[T any](ctx context.Context, k *KubeReader, path string) ([]T, error) {
	var out []T
	q := url.Values{"limit": {"250"}}
	for page := 0; page < 80; page++ {
		body, err := k.get(ctx, path, q)
		if err != nil {
			return nil, err
		}
		var batch struct {
			Metadata struct{ Continue string }
			Items    []T
		}
		err = json.NewDecoder(io.LimitReader(body, 32<<20)).Decode(&batch)
		body.Close()
		if err != nil || batch.Items == nil {
			return nil, errors.New("Kubernetes liste yanıtı geçersiz")
		}
		out = append(out, batch.Items...)
		if batch.Metadata.Continue == "" {
			return out, nil
		}
		q.Set("continue", batch.Metadata.Continue)
	}
	return nil, errors.New("Kubernetes envanter boyutu sınırı aşıldı")
}

type kubeLog struct {
	pod, uid, container string
	restart             int
	previous, current   bool
	origin              model.KubeOrigin
}
type kubeTarget struct {
	resource model.KubeResource
	state    string
	logs     []kubeLog
	events   []model.Event
	podNames []string
}

func (t *kubeTarget) issue(s string) {
	if !slices.Contains(t.resource.Issues, s) {
		t.resource.Issues = append(t.resource.Issues, s)
	}
}
func (t *kubeTarget) unhealthy(s string) {
	t.issue(s)
	if t.state == "running" || t.state == "unknown" {
		t.state = s
	}
}
func (t *kubeTarget) source() model.Source {
	r := t.resource
	return model.Source{Kind: model.Kubernetes, Key: r.Key(), Name: r.Label(), Detail: r.OwnerKind + " " + r.Owner, State: t.state, Kube: &r}
}

func (k *KubeReader) Discover(ctx context.Context) model.Inventory {
	inv := model.Inventory{Host: k.config.Cluster, IP: localIP(), Sources: []model.Source{}}
	if k.host != nil {
		inv = k.host.Discover(ctx)
	}
	inv.Cluster = &model.KubeCluster{Name: k.config.Cluster, Namespaces: []string{}}
	k.targets = map[string]*kubeTarget{}
	if k.restarts == nil {
		k.restarts = map[string]*restartHistory{}
	}
	for key, h := range k.restarts {
		if time.Since(h.seen) > 5*time.Minute {
			delete(k.restarts, key)
		}
	}
	var issues []string
	add := func(t *kubeTarget) {
		k.targets[t.resource.Key()] = t
		inv.Sources = append(inv.Sources, t.source())
	}
	report := func(scope string, err error) {
		if len(issues) < 7 {
			issues = append(issues, fmt.Sprintf("Kubernetes %s · %v", scope, err))
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	k.sampleNode(ctx)
	defer cancel()
	if k.config.Nodes {
		nodes, err := listKube[kubeObject](ctx, k, "/api/v1/nodes")
		if err != nil {
			report("Node", err)
		} else {
			inv.Cluster.NodeInventory = true
			usage := k.usage(ctx, "", "nodes")
			for _, n := range nodes {
				t := &kubeTarget{resource: model.KubeResource{Cluster: k.config.Cluster, Kind: "Node", UID: n.Metadata.UID, Name: n.Metadata.Name, Desired: 1, Usage: usage.forNames([]string{n.Metadata.Name}, "")}, state: "unknown"}
				for _, cond := range n.Status.Conditions {
					if cond.Type == "Ready" {
						if cond.Status == "True" {
							t.state = "running"
							t.resource.Ready = 1
						} else {
							t.unhealthy("NodeNotReady")
						}
					}
				}
				if t.state == "unknown" {
					t.unhealthy("NodeNotReady")
				}
				add(t)
			}
		}
	}
	for _, ns := range k.config.Namespaces {
		if ctx.Err() != nil {
			report(ns, ctx.Err())
			break
		}
		targets, err := k.namespace(ctx, ns)
		if err != nil {
			report(ns, err)
		}
		if err == nil || targets != nil {
			inv.Cluster.Namespaces = append(inv.Cluster.Namespaces, ns)
		}
		for _, t := range targets {
			add(t)
		}
	}
	inv.Cluster.Issue = strings.Join(issues, " · ")
	return inv
}

func (k *KubeReader) namespace(ctx context.Context, ns string) ([]*kubeTarget, error) {
	apps := "/apis/apps/v1/namespaces/" + ns + "/"
	core := "/api/v1/namespaces/" + ns + "/"
	byUID := map[string]*kubeTarget{}
	targets := []*kubeTarget{}
	create := func(kind, name, uid string) *kubeTarget {
		t := &kubeTarget{resource: model.KubeResource{Cluster: k.config.Cluster, Namespace: ns, Kind: kind, Name: name, UID: uid}, state: "running"}
		targets = append(targets, t)
		if kind != "Container" {
			byUID[uid] = t
		}
		return t
	}
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		objs, err := listKube[kubeObject](ctx, k, apps+strings.ToLower(kind)+"s")
		if err != nil {
			return nil, fmt.Errorf("%s · %w", kind, err)
		}
		for _, o := range objs {
			if o.Metadata.Namespace != ns {
				continue
			}
			r := create(kind, o.Metadata.Name, o.Metadata.UID)
			if kind == "DaemonSet" {
				r.resource.Desired = o.Status.DesiredNumberScheduled
				r.resource.Ready = o.Status.NumberReady
			} else {
				r.resource.Desired = 1
				if o.Spec.Replicas != nil {
					r.resource.Desired = *o.Spec.Replicas
				}
				r.resource.Ready = o.Status.ReadyReplicas
			}
			if r.resource.Ready < r.resource.Desired {
				r.unhealthy("ReplicaUnavailable")
			}
		}
	}
	replicas, err := listKube[kubeObject](ctx, k, apps+"replicasets")
	if err != nil {
		return nil, fmt.Errorf("ReplicaSet · %w", err)
	}
	owner := func(m kubeMeta) *kubeTarget {
		for _, ref := range m.OwnerReferences {
			if !ref.Controller {
				continue
			}
			t := byUID[ref.UID]
			if t == nil {
				return nil
			}
			if ref.Kind == "ReplicaSet" && t.resource.Kind == "Deployment" || t.resource.Kind == ref.Kind && t.resource.Name == ref.Name && slices.Contains([]string{"Deployment", "DaemonSet", "StatefulSet"}, ref.Kind) {
				return t
			}
		}
		return nil
	}
	for _, rs := range replicas {
		if rs.Metadata.Namespace == ns {
			if parent := owner(rs.Metadata); parent != nil && parent.resource.Kind == "Deployment" {
				byUID[rs.Metadata.UID] = parent
			}
		}
	}
	pods, err := listKube[kubeObject](ctx, k, core+"pods")
	if err != nil {
		return nil, fmt.Errorf("Pod · %w", err)
	}
	usage := k.usage(ctx, ns, "pods")
	for _, p := range pods {
		m := p.Metadata
		if m.Namespace != ns || !model.KubeName(m.Name) {
			continue
		}
		if metric, ok := usage.rows[m.Name]; ok && ((metric.Metadata.UID != "" && metric.Metadata.UID != m.UID) || metric.Timestamp.Before(m.CreationTimestamp)) {
			delete(usage.rows, m.Name)
		}
		usage.addLocal(k.local, p)
		parent := owner(m)
		pod := create("Pod", m.Name, m.UID)
		pod.resource.Pod = m.Name
		pod.resource.Node = p.Spec.NodeName
		pod.podNames = []string{m.Name}
		if parent != nil {
			pod.resource.Owner = parent.resource.Name
			pod.resource.OwnerKind = parent.resource.Kind
			parent.podNames = append(parent.podNames, m.Name)
		}
		if p.Status.Phase == "Pending" || p.Status.Phase == "Failed" {
			pod.unhealthy(p.Status.Phase)
		}
		if p.Status.Phase == "Succeeded" {
			pod.state = "completed"
		}
		if p.Status.Phase == "Unknown" {
			pod.state = "unknown"
		}
		statuses := map[string]kubeStatus{}
		for _, ss := range [][]kubeStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses, p.Status.EphemeralContainerStatuses} {
			for _, s := range ss {
				statuses[s.Name] = s
			}
		}
		containers := slices.Concat(p.Spec.Containers, p.Spec.InitContainers, p.Spec.EphemeralContainers)
		for index, container := range containers {
			name := container.Name
			if !model.KubeName(name) {
				continue
			}
			c := create("Container", name, m.UID)
			c.resource.Pod = m.Name
			c.resource.Node = p.Spec.NodeName
			c.resource.Owner = pod.resource.Owner
			c.resource.OwnerKind = pod.resource.OwnerKind
			c.resource.Usage = usage.forNames(pod.podNames, name)
			st, found := statuses[name]
			c.resource.Desired = 1
			if st.Ready {
				c.resource.Ready = 1
			}
			if !st.Ready && st.State.Running != nil {
				c.state = "NotReady"
			}
			c.resource.Restarts = st.RestartCount
			if found {
				c.resource.RecentRestarts = k.recentRestarts(m.UID+"/"+name, st.RestartCount, time.Now())
			}
			if !found || st.State.Waiting != nil {
				c.unhealthy("Pending")
				if st.State.Waiting != nil {
					switch st.State.Waiting.Reason {
					case "CrashLoopBackOff":
						c.unhealthy("CrashLoopBackOff")
						c.state = "CrashLoopBackOff"
					case "ImagePullBackOff", "ErrImagePull":
						c.unhealthy("ImagePullBackOff")
						c.state = "ImagePullBackOff"
					}
				}
			}
			if st.State.Terminated != nil {
				switch st.State.Terminated.Reason {
				case "OOMKilled":
					c.unhealthy("OOMKilled")
				case "Completed":
					c.state = "completed"
				default:
					c.unhealthy("Failed")
				}
			}
			if last := st.LastState.Terminated; last != nil && last.Reason == "OOMKilled" && time.Since(last.FinishedAt) < 5*time.Minute && time.Until(last.FinishedAt) < time.Minute {
				c.unhealthy("OOMKilled")
			}
			origin := model.KubeOrigin{Cluster: k.config.Cluster, Namespace: ns, Workload: pod.resource.Owner, WorkloadKind: pod.resource.OwnerKind, Pod: m.Name, PodUID: m.UID, Container: name}
			log := kubeLog{pod: m.Name, uid: m.UID, container: name, restart: st.RestartCount, previous: st.LastState.Terminated != nil, current: found && st.State.Waiting == nil, origin: origin}
			c.logs = []kubeLog{log}
			// Completed init and ephemeral containers still contribute logs and
			// health issues, but are not ongoing readiness targets.
			if index < len(p.Spec.Containers) {
				pod.resource.Desired++
				pod.resource.Ready += c.resource.Ready
			}
			pod.absorb(c)
		}
		if pod.state == "running" {
			if pod.resource.Ready < pod.resource.Desired {
				pod.state = "NotReady"
			}
			for _, cond := range p.Status.Conditions {
				if cond.Type == "Ready" && cond.Status != "True" {
					pod.state = "NotReady"
				}
			}
		}
		if parent != nil {
			parent.absorb(pod)
		}
	}
	for _, t := range targets {
		if t.resource.Kind != "Container" {
			t.resource.Usage = usage.forNames(t.podNames, "")
		}
	}
	events, err := listKube[kubeObject](ctx, k, core+"events")
	if err != nil {
		return targets, fmt.Errorf("Events · %w", err)
	}
	// Node events are namespaced too. Never query an extra namespace
	// or grant access to all Events simply because nodes were requested.
	for _, t := range k.targets {
		if t.resource.Kind == "Node" {
			byUID[t.resource.UID] = t
		}
	}
	attachKubeEvents(ns, events, byUID, targets)
	return targets, nil
}

func (t *kubeTarget) absorb(other *kubeTarget) {
	t.logs = append(t.logs, other.logs...)
	t.resource.RecentRestarts = max(t.resource.RecentRestarts, other.resource.RecentRestarts)
	t.resource.Restarts = max(t.resource.Restarts, other.resource.Restarts)
	for _, reason := range other.resource.Issues {
		t.unhealthy(reason)
	}
}

// A lifetime restart counter is not a rate. Establish a baseline for each
// container incarnation and keep only increments seen in the last five minutes.
type restartDelta struct {
	at    time.Time
	count int
}
type restartHistory struct {
	seen    time.Time
	count   int
	changes []restartDelta
}

func (k *KubeReader) recentRestarts(key string, count int, at time.Time) int {
	h := k.restarts[key]
	if h == nil || h.count > count || at.Sub(h.seen) >= 5*time.Minute {
		k.restarts[key] = &restartHistory{seen: at, count: count}
		return 0
	}
	if count > h.count {
		h.changes = append(h.changes, restartDelta{at, count - h.count})
	}
	h.count = count
	h.seen = at
	total := 0
	for len(h.changes) > 0 && at.Sub(h.changes[0].at) >= 5*time.Minute {
		h.changes = h.changes[1:]
	}
	for _, d := range h.changes {
		total += d.count
	}
	return total
}
