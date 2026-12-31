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
	Kind    string   `json:"kind"`
	Key     string   `json:"key"`
	Name    string   `json:"name"`
	Detail  string   `json:"detail"`
	State   string   `json:"state"`
	Compose *Compose `json:"compose,omitempty"`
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
	Partial   bool    `json:"partial,omitempty"`
	DockerKey string  `json:"dockerKey,omitempty"`
	SourceID  int64   `json:"sourceId"`
	From      int64   `json:"from"`
	To        int64   `json:"to"`
	Events    []Event `json:"events"`
}
