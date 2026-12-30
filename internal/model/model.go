// Package model defines the versioned agent-to-server wire format.
// All timestamps are Unix milliseconds. Intervals include From and exclude To.
package model

// Existing agents append Docker discovery failures after any systemd errors.
const DockerInventoryIssue = "Docker envanteri alınamadı."

type Source struct {
	Kind   string `json:"kind"`
	Key    string `json:"key"`
	Name   string `json:"name"`
	Detail string `json:"detail"`
	State  string `json:"state"`
}
type Inventory struct {
	Host    string            `json:"host"`
	IP      string            `json:"ip"`
	Sources []Source          `json:"sources"`
	Issue   string            `json:"issue"`
	Errors  map[string]string `json:"errors,omitempty"`
}
type Watch struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"`
	Key  string `json:"key"`
	From int64  `json:"from"`
}
type Event struct {
	UID     string `json:"uid"`
	At      int64  `json:"at"`
	Level   string `json:"level"`
	Message string `json:"message"`
}
type Batch struct {
	Partial  bool    `json:"partial,omitempty"`
	SourceID int64   `json:"sourceId"`
	From     int64   `json:"from"`
	To       int64   `json:"to"`
	Events   []Event `json:"events"`
}
