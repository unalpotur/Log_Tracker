package model

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const Kubernetes = "kubernetes"

var kubeName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9.]*[a-z0-9])?$`)
var kubeUID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,128}$`)

func KubeName(s string) bool {
	return len(s) <= 253 && kubeName.MatchString(s) && !strings.Contains(s, "..")
}

type Usage struct {
	Local        bool     `json:"local,omitempty"`
	ProcessGPU   bool     `json:"processGPU,omitempty"`
	CPU          *int64   `json:"cpuMilli,omitempty"`
	Memory       *int64   `json:"memoryBytes,omitempty"`
	GPU          *float64 `json:"gpuPercent,omitempty"`
	At           int64    `json:"at,omitempty"`
	MetricsIssue string   `json:"metricsIssue,omitempty"`
	GPUIssue     string   `json:"gpuIssue,omitempty"`
}

// A resource is a selectable, immutable identity. Names are display data.
// Only the collector resolves these identities into Kubernetes API requests.
type KubeResource struct {
	RecentRestarts int      `json:"recentRestarts"`
	Cluster        string   `json:"cluster"`
	Namespace      string   `json:"namespace,omitempty"`
	Kind           string   `json:"kind"`
	Name           string   `json:"name"`
	UID            string   `json:"uid"`
	Owner          string   `json:"owner,omitempty"`
	OwnerKind      string   `json:"ownerKind,omitempty"`
	Pod            string   `json:"pod,omitempty"`
	Node           string   `json:"node,omitempty"`
	Desired        int      `json:"desired"`
	Ready          int      `json:"ready"`
	Restarts       int      `json:"restarts"`
	Issues         []string `json:"issues,omitempty"`
	Usage          *Usage   `json:"usage,omitempty"`
}

func (r KubeResource) Key() string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join([]string{r.Cluster, r.Namespace, r.Kind, r.UID, r.Name}, "/"))))
}
func (r KubeResource) Label() string {
	parts := []string{r.Cluster}
	if r.Namespace != "" {
		parts = append(parts, r.Namespace)
	}
	parts = append(parts, r.Kind)
	if r.Kind == "Container" {
		parts = append(parts, r.Pod)
	}
	return strings.Join(append(parts, r.Name), "/")
}
func (r KubeResource) Valid() bool {
	if !KubeName(r.Cluster) || !KubeName(r.Name) || !kubeUID.MatchString(r.UID) || len(r.Label()) > 512 ||
		!slices.Contains([]string{"Node", "Deployment", "DaemonSet", "StatefulSet", "Pod", "Container"}, r.Kind) ||
		(r.Kind == "Node") != (r.Namespace == "") ||
		(r.Kind == "Container" && r.Pod == "") || r.Desired < 0 || r.Ready < 0 || r.Restarts < 0 || r.RecentRestarts < 0 || r.RecentRestarts > r.Restarts || len(r.Issues) > 8 {
		return false
	}
	for _, s := range []string{r.Node, r.Namespace, r.Owner, r.Pod} {
		if s != "" && !KubeName(s) {
			return false
		}
	}
	if !slices.Contains([]string{"", "Deployment", "StatefulSet", "DaemonSet"}, r.OwnerKind) {
		return false
	}
	for _, s := range r.Issues {
		if !slices.Contains([]string{"CrashLoopBackOff", "OOMKilled", "ImagePullBackOff", "Pending", "NodeNotReady", "ReplicaUnavailable", "Failed"}, s) {
			return false
		}
	}
	if u := r.Usage; u != nil {
		if u.At < 0 || u.CPU != nil && *u.CPU < 0 || u.Memory != nil && *u.Memory < 0 || u.GPU != nil && (*u.GPU < 0 || *u.GPU > 100) {
			return false
		}
		for _, v := range []string{u.MetricsIssue, u.GPUIssue} {
			if !slices.Contains([]string{"", "disabled", "unavailable", "forbidden", "incomplete", "noPods", "warming", "noProcess"}, v) {
				return false
			}
		}
	}
	return true
}

// Preserve the physical origin even after a rollout changes the Pod set.
type KubeOrigin struct {
	Cluster      string `json:"cluster"`
	Namespace    string `json:"namespace,omitempty"`
	Workload     string `json:"workload,omitempty"`
	WorkloadKind string `json:"workloadKind,omitempty"`
	Pod          string `json:"pod,omitempty"`
	PodUID       string `json:"podUid,omitempty"`
	Container    string `json:"container,omitempty"`
	Event        bool   `json:"event,omitempty"`
}

func (o KubeOrigin) Matches(r KubeResource) bool {
	if o.Cluster != r.Cluster || o.Namespace != r.Namespace || !slices.Contains([]string{"", "Deployment", "StatefulSet", "DaemonSet"}, o.WorkloadKind) {
		return false
	}
	for _, s := range []string{o.Workload, o.Pod, o.Container} {
		if s != "" && !KubeName(s) {
			return false
		}
	}
	if o.Pod != "" && !kubeUID.MatchString(o.PodUID) || o.Pod == "" && o.PodUID != "" || !o.Event && (o.Pod == "" || o.Container == "") {
		return false
	}
	switch r.Kind {
	case "Node":
		return o.Event && o.Pod == ""
	case "Pod":
		return o.PodUID == r.UID && o.Pod == r.Name
	case "Container":
		return o.PodUID == r.UID && o.Pod == r.Pod && o.Container == r.Name
	default:
		return o.WorkloadKind == r.Kind && o.Workload == r.Name
	}
}

// Each scope listed here was read successfully, even if it was empty.
// Other scopes are unknown and cannot prove that a tracked object vanished.
type KubeCluster struct {
	NodeInventory bool     `json:"nodeInventory,omitempty"`
	Issue         string   `json:"issue,omitempty"`
	Name          string   `json:"name"`
	Namespaces    []string `json:"namespaces"`
}

func (c KubeCluster) Valid() bool {
	if len(c.Issue) > 2048 || !KubeName(c.Name) || len(c.Name) > 63 || len(c.Namespaces) > 100 {
		return false
	}
	for i, n := range c.Namespaces {
		if !KubeName(n) || len(n) > 63 || strings.Contains(n, ".") || slices.Contains(c.Namespaces[:i], n) {
			return false
		}
	}
	return true
}

func (c *KubeCluster) Includes(r KubeResource) bool {
	if c == nil || c.Name != r.Cluster {
		return false
	}
	if r.Kind == "Node" {
		return c.NodeInventory
	}
	return slices.Contains(c.Namespaces, r.Namespace)
}
