//go:build linux

package collector

import (
	"os"
	"testing"
)

func TestGPUFailureReasons(t *testing.T) {
	for input, want := range map[string]string{
		"Failed to initialize NVML: Driver/library version mismatch\nNVML library version: 580.196": "version_mismatch",
		"No devices were found":    "no_device",
		"Insufficient Permissions": "permission_denied",
		"NVIDIA-SMI has failed because it couldn't communicate with the NVIDIA driver.": "driver_unavailable",
		"unknown, token=must-not-leak": "query_failed",
	} {
		if got := gpuFailure(input, os.ErrInvalid, false); got != want {
			t.Fatalf("%q: got %s want %s", input, got, want)
		}
	}
	if gpuFailure("", os.ErrPermission, false) != "permission_denied" || gpuFailure("", nil, false) != "invalid_output" || gpuFailure("", nil, true) != "timeout" {
		t.Fatal("invalid GPU error classification")
	}
}

func TestMetricCPUAndMemory(t *testing.T) {
	prev := cpuCounters("cpu  100 20 50 300 30 0 0 0 10 2")
	cur := cpuCounters("cpu  120 25 60 340 40 5 5 5 30 7")
	if prev.total != 500 || cur.total != 600 || prev.idle != 330 || cur.idle != 380 {
		t.Fatal(prev, cur)
	}
	if busy := cpuPercent(prev, cur); busy == nil || *busy != 50 {
		t.Fatal("guest/iowait counted as busy")
	}
	if idle := cpuPercent(cur, cpuTimes{610, 390}); idle == nil || *idle != 0 {
		t.Fatal("lost idle sample")
	}
	for _, v := range []cpuTimes{cur, prev, cpuCounters("cpu  1 2 nope"), {700, 600}, {700, 379}} {
		if cpuPercent(cur, v) != nil {
			t.Fatal("counter reset appeared as a measurement", v)
		}
	}
	m := memoryUsage("MemFree: 42 kB\nMemTotal: 1024 kB\nMemAvailable: 256 kB\n")
	if m == nil || m.Total != 1<<20 || m.Used != 768*1024 {
		t.Fatal(m)
	}
	for _, bad := range []string{"", "MemTotal: 42 kB", "MemTotal: 1 kB\nMemAvailable: 2 kB", "MemTotal: ten kB\nMemAvailable: 4 kB"} {
		if memoryUsage(bad) != nil {
			t.Fatal("invalid memory counters")
		}
	}
}

func TestMetricLocalMounts(t *testing.T) {
	mounts := localMounts(`20 1 0:1 / / rw - ext4 /dev/sda1 rw
21 1 0:2 / /data\040disk rw - xfs /dev/sda2 rw
22 1 0:3 / /data\040disk rw - xfs /dev/sda2 rw
23 1 0:4 /private /srv/bind rw - ext4 /dev/sda1 rw
24 1 0:5 / /snap/loop ro - squashfs /dev/loop0 ro
25 1 0:6 / /docker/overlay rw - overlay overlay rw
26 1 0:7 / /remote rw - nfs v100:/store rw
27 1 0:8 / /run rw - tmpfs tmpfs rw
28 1 0:9 / /var rw - ext4 /dev/mapper/var rw`)
	if len(mounts) != 3 || mounts[0] != "/" || mounts[1] != "/data disk" || mounts[2] != "/var" {
		t.Fatal(mounts)
	}
}

func TestMetricNvidia(t *testing.T) {
	devices := parseGPUs("0, NVIDIA RTX 3050, 0, 6144, 8192, 61\n1, \"Accelerator, B\", [N/A], N/A, N/A, [Not Supported]\n")
	if len(devices) != 2 {
		t.Fatal(devices)
	}
	g := devices[0]
	if g.Percent == nil || *g.Percent != 0 || g.Memory == nil || g.Memory.Used != 6<<30 || g.Memory.Total != 8<<30 || g.Temperature == nil || *g.Temperature != 61 {
		t.Fatal(g)
	}
	g = devices[1]
	if g.Index != 1 || g.Name != "Accelerator, B" || g.Memory != nil || g.Percent != nil || g.Temperature != nil {
		t.Fatal(g)
	}
	if len(parseGPUs("0,broken\n")) != 0 || len(parseGPUs("not a GPU")) != 0 {
		t.Fatal("accepted diagnostic output")
	}
}
