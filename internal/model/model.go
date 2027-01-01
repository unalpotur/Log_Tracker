// Package model defines the versioned agent-to-server wire format.
// All timestamps are Unix milliseconds. Intervals include From and exclude To.
package model

import "strings"

// Existing agents append Docker discovery failures after any systemd errors.
const DockerInventoryIssue = "Docker envanteri alınamadı."

type Compose struct {
	Project string `json:"project"`
	Service string `json:"service"`
	OneOff  bool   `json:"oneOff,omitempty"`
}

func (c Compose) Valid() bool {
	return (c.OneOff || (c.Project != "" && c.Service != "")) &&
		len(c.Project) <= 512 && len(c.Service) <= 512 && !strings.ContainsAny(c.Project+c.Service, "\x00\r\n\t")
}

type Source struct {
	Kube    *KubeResource `json:"kube,omitempty"`
	Kind    string        `json:"kind"`
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	Detail  string        `json:"detail"`
	State   string        `json:"state"`
	Compose *Compose      `json:"compose,omitempty"`
}

// QueueReport contains counters only. PendingDocker holds logical source IDs
// whose previous physical container must remain addressable during replay.
type QueueReport struct {
	Rejected       int64   `json:"rejected,omitempty"`
	RejectedSource int64   `json:"rejectedSource,omitempty"`
	Batches        int64   `json:"batches"`
	Events         int64   `json:"events"`
	Bytes          int64   `json:"bytes"`
	Limit          int64   `json:"limit"`
	Oldest         int64   `json:"oldest"`
	Full           bool    `json:"full"`
	PendingDocker  []int64 `json:"pendingDocker,omitempty"`
	ReportedAt     int64   `json:"reportedAt,omitempty"`
}
type Inventory struct {
	Cluster *KubeCluster      `json:"cluster,omitempty"`
	Queue   *QueueReport      `json:"queue,omitempty"`
	Host    string            `json:"host"`
	IP      string            `json:"ip"`
	Sources []Source          `json:"sources"`
	Issue   string            `json:"issue"`
	Errors  map[string]string `json:"errors,omitempty"`
}
type Watch struct {
	FilePosition  string `json:"filePosition,omitempty"`
	Multiline     bool   `json:"multiline,omitempty"`
	Since         int64  `json:"since,omitempty"`
	JournalCursor string `json:"-"`
	ID            int64  `json:"id"`
	Kind          string `json:"kind"`
	Key           string `json:"key"`
	From          int64  `json:"from"`
}
type Event struct {
	Kube    *KubeOrigin `json:"kube,omitempty"`
	UID     string      `json:"uid"`
	At      int64       `json:"at"`
	Level   string      `json:"level"`
	Message string      `json:"message"`
}
type Batch struct {
	FilePosition string  `json:"filePosition,omitempty"`
	Since        int64   `json:"since,omitempty"`
	Partial      bool    `json:"partial,omitempty"`
	DockerKey    string  `json:"dockerKey,omitempty"`
	SourceID     int64   `json:"sourceId"`
	From         int64   `json:"from"`
	To           int64   `json:"to"`
	Events       []Event `json:"events"`
}
