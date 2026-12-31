package model

import (
	"path"
	"regexp"
	"strings"
)

// Missing measurements are distinct from genuine zeroes. Sizes are bytes.
type Memory struct {
	Used  int64 `json:"used"`
	Total int64 `json:"total"`
}

type Disk struct {
	Mount string `json:"mount"`
	Memory
	Available int64 `json:"available"`
}

type GPU struct {
	Index       int      `json:"index"`
	Name        string   `json:"name"`
	Percent     *float64 `json:"percent"`
	Temperature *float64 `json:"temperature"`
	Memory      *Memory  `json:"memory"`
}

// The loaded kernel module, the module on disk and the system NVML library
// are independent. Never substitute the NVML API version for a driver build.
type GPUDriver struct {
	Running   string `json:"running,omitempty"`
	Installed string `json:"installed,omitempty"`
	Library   string `json:"library,omitempty"`
	Reader    string `json:"reader,omitempty"`
}

var driverVersion = regexp.MustCompile(`^[0-9]{1,6}(\.[0-9]{1,6}){1,3}$`)

func ValidDriverVersion(v string) bool { return driverVersion.MatchString(v) }

func (m Metrics) GPUMismatch() bool {
	d := m.GPUDriver
	return m.GPUReason == "version_mismatch" || (d != nil && d.Running != "" &&
		((d.Installed != "" && d.Installed != d.Running) || (d.Library != "" && d.Library != d.Running)))
}

type Metrics struct {
	CPU       *float64   `json:"cpuPercent"`
	Memory    *Memory    `json:"memory"`
	Disks     []Disk     `json:"disks"`
	GPUs      []GPU      `json:"gpus"`
	GPUStatus string     `json:"gpuStatus"`
	GPUReason string     `json:"gpuReason,omitempty"`
	GPUDriver *GPUDriver `json:"gpuDriver,omitempty"`
}

func (m Memory) Valid() bool {
	return m.Total > 0 && m.Used >= 0 && m.Used <= m.Total
}
func percent(v *float64) bool { return v == nil || (*v >= 0 && *v <= 100) }

const MaxDisks = 32
const MaxGPUs = 32

func (m Metrics) Valid() bool {
	if d := m.GPUDriver; d != nil {
		if d.Reader != "" && d.Reader != "nvml" && d.Reader != "nvidia-smi" {
			return false
		}
		for _, v := range []string{d.Running, d.Installed, d.Library} {
			if v != "" && !ValidDriverVersion(v) {
				return false
			}
		}
	}
	if m.CPU == nil && m.Memory == nil && len(m.Disks) == 0 && len(m.GPUs) == 0 {
		return false
	}
	if !percent(m.CPU) || (m.Memory != nil && !m.Memory.Valid()) || len(m.Disks) > MaxDisks || len(m.GPUs) > MaxGPUs {
		return false
	}
	if (len(m.GPUs) > 0 && m.GPUStatus != "ok") || (len(m.GPUs) == 0 && m.GPUStatus != "unsupported" && m.GPUStatus != "unavailable") {
		return false
	}
	// Accept earlier agents without a reason. Never retain raw driver output.
	switch m.GPUReason {
	case "":
	case "smi_missing":
		if m.GPUStatus != "unsupported" {
			return false
		}
	case "device_hidden", "permission_denied", "version_mismatch", "driver_unavailable", "timeout", "no_device", "invalid_output", "query_failed":
		if m.GPUStatus != "unavailable" {
			return false
		}
	default:
		return false
	}
	mounts := map[string]bool{}
	for _, d := range m.Disks {
		if !path.IsAbs(d.Mount) || path.Clean(d.Mount) != d.Mount || len(d.Mount) > 256 || strings.ContainsAny(d.Mount, "\x00\r\n\t") || mounts[d.Mount] || !d.Valid() || d.Available < 0 || d.Available > d.Total-d.Used {
			return false
		}
		mounts[d.Mount] = true
	}
	indices := map[int]bool{}
	for _, g := range m.GPUs {
		if g.Index < 0 || g.Index > 65535 || indices[g.Index] || strings.TrimSpace(g.Name) == "" || len(g.Name) > 160 || strings.ContainsAny(g.Name, "\x00\r\n\t") || !percent(g.Percent) || (g.Memory != nil && !g.Memory.Valid()) || (g.Temperature != nil && (*g.Temperature < -100 || *g.Temperature > 200)) {
			return false
		}
		indices[g.Index] = true
	}
	return true
}
