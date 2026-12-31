//go:build linux

package collector

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"logscope/internal/model"
)

func TestNVMLMeasurements(t *testing.T) {
	closed := 0
	api := nvml{
		init:     func() int32 { return 0 },
		shutdown: func() int32 { closed++; return 0 },
		count:    func(n *uint32) int32 { *n = 3; return 0 },
		handle: func(index uint32, h *uintptr) int32 {
			if index == 1 {
				return 4
			}
			*h = uintptr(index + 1)
			return 0
		},
		name: func(_ uintptr, b *byte, _ uint32) int32 { *b = 'X'; return 0 },
		usage: func(h uintptr, u *utilization) int32 {
			if h == 3 {
				return 3
			}
			u.gpu = 0
			return 0
		},
		memory: func(h uintptr, m *deviceMemory) int32 {
			if h == 3 {
				return 3
			}
			m.total = 6 << 30
			m.used = 4741 << 20
			return 0
		},
		temp: func(h uintptr, sensor uint32, v *uint32) int32 {
			if h == 3 || sensor != 0 {
				return 3
			}
			*v = 77
			return 0
		},
	}
	result := api.query()
	if result.Reason != "" || closed != 1 || len(result.GPUs) != 2 {
		t.Fatal(result, closed)
	}
	g := result.GPUs[0]
	if g.Index != 0 || g.Name != "X" || g.Percent == nil || *g.Percent != 0 || *g.Temperature != 77 || g.Memory.Used != 4741<<20 || g.Memory.Total != 6<<30 {
		t.Fatal(g)
	}
	if g := result.GPUs[1]; g.Index != 2 || g.Percent != nil || g.Temperature != nil || g.Memory != nil {
		t.Fatal(g)
	}
	api.count = func(n *uint32) int32 { *n = 0; return 0 }
	if r := api.query(); r.Reason != "no_device" || closed != 2 {
		t.Fatal(r, closed)
	}
	for code, reason := range map[int32]string{18: "version_mismatch", 4: "permission_denied", 17: "permission_denied", 9: "driver_unavailable", 10: "timeout", 999: "query_failed"} {
		api.init = func() int32 { return code }
		if r := api.query(); r.Reason != reason || closed != 2 {
			t.Fatal(r, closed)
		}
	}
}

func TestGPUProbeSelection(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	script := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	probe := func(cmd string, deadline time.Duration) model.Metrics {
		ctx, cancel := context.WithTimeout(t.Context(), deadline)
		defer cancel()
		m := model.Metrics{CPU: new(float64), GPUDriver: &model.GPUDriver{}}
		readGPU(ctx, &m, cmd)
		if !m.Valid() {
			t.Fatal("invalid result", m)
		}
		return m
	}
	cmd := script("probe", `echo '{"gpus":[{"name":"NVML sample","index":1,"percent":20}]}'`)
	if m := probe(cmd, time.Second); m.GPUStatus != "ok" || m.GPUs[0].Index != 1 || m.GPUDriver.Reader != "nvml" {
		t.Fatal(m)
	}
	script("probe", "exit 1")
	if m := probe(cmd, time.Second); m.GPUStatus != "unsupported" {
		t.Fatal(m)
	}
	script("nvidia-smi", "echo '0, Fallback, 0, 1100, 6144, 72'")
	if m := probe(cmd, time.Second); m.GPUStatus != "ok" || m.GPUs[0].Name != "Fallback" || m.GPUDriver.Reader != "nvidia-smi" {
		t.Fatal(m)
	}
	script("probe", `echo '{"reason":"version_mismatch"}'`)
	if m := probe(cmd, time.Second); m.GPUReason != "version_mismatch" || m.GPUDriver.Reader != "nvml" || len(m.GPUs) != 0 {
		t.Fatal(m)
	}
	script("probe", "exec /bin/sleep 3")
	if m := probe(cmd, 50*time.Millisecond); m.GPUReason != "timeout" {
		t.Fatal(m)
	}
	script("probe", "exit 1")
	script("nvidia-smi", "echo 'Failed to initialize NVML: Driver/library version mismatch' >&2; exit 1")
	if m := probe(cmd, time.Second); m.GPUReason != "version_mismatch" || m.GPUDriver.Reader != "nvidia-smi" {
		t.Fatal(m)
	}
}

func TestGPUDriverSources(t *testing.T) {
	dir := t.TempDir()
	const build = "601.32.03"
	for _, version := range []string{"1", "bad.output", build} {
		d := filepath.Join(dir, version)
		if err := os.Mkdir(d, 0700); err != nil {
			t.Fatal(err)
		}
		name := "libnvidia-ml.so." + version
		if err := os.WriteFile(filepath.Join(d, name), nil, 0600); err != nil {
			t.Fatal(err)
		}
		if version != "1" {
			if err := os.Symlink(name, filepath.Join(d, "libnvidia-ml.so.1")); err != nil {
				t.Fatal(err)
			}
		}
		v := systemNVMLVersion([]string{d})
		if version == build && v != build || version != build && v != "" {
			t.Fatal(version, v)
		}
	}
	t.Setenv("PATH", dir)
	for _, out := range []string{build, "driver diagnostic"} {
		if err := os.WriteFile(filepath.Join(dir, "modinfo"), []byte("#!/bin/sh\necho '"+out+"'\n"), 0700); err != nil {
			t.Fatal(err)
		}
		d := driverInfo(t.Context())
		if (out == build && d.Installed != build) || (out != build && d.Installed != "") {
			t.Fatal(out, d)
		}
	}
}
