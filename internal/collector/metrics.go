//go:build linux

package collector

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"logscope/internal/model"
)

type cpuTimes struct{ total, idle uint64 }

// Guest ticks are already accounted for by user/nice. Idle includes iowait.
func cpuCounters(line string) cpuTimes {
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuTimes{}
	}
	var v cpuTimes
	for i, s := range fields[1:min(9, len(fields))] {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			return cpuTimes{}
		}
		v.total += n
		if i == 3 || i == 4 {
			v.idle += n
		}
	}
	return v
}

func readCPU() cpuTimes {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil {
		return cpuTimes{}
	}
	return cpuCounters(line)
}

func cpuPercent(prev, cur cpuTimes) *float64 {
	if prev.total == 0 || cur.total <= prev.total || cur.idle < prev.idle {
		return nil
	}
	total, idle := cur.total-prev.total, cur.idle-prev.idle
	if idle > total {
		return nil
	}
	v := math.Round(float64(total-idle)*1000/float64(total)) / 10
	return &v
}

func memoryUsage(data string) *model.Memory {
	var total, available int64 = 0, -1
	for line := range strings.Lines(data) {
		f := strings.Fields(line)
		if len(f) != 3 || f[2] != "kB" || (f[0] != "MemTotal:" && f[0] != "MemAvailable:") {
			continue
		}
		n, err := strconv.ParseInt(f[1], 10, 53)
		if err != nil || n < 0 {
			return nil
		}
		if f[0] == "MemTotal:" {
			total = n * 1024
		} else {
			available = n * 1024
		}
	}
	if total <= 0 || available < 0 || available > total {
		return nil
	}
	return &model.Memory{Used: total - available, Total: total}
}

// Ignore network filesystems, pseudo filesystems, bind mounts and container
// layers. The root mount is included even when the agent runs on overlayfs.
func localMounts(data string) []string {
	mounts := []string{"/"}
	seen := map[string]bool{"/": true}
	for line := range strings.Lines(data) {
		before, after, ok := strings.Cut(line, " - ")
		fields, fs := strings.Fields(before), strings.Fields(after)
		if !ok || len(fields) < 6 || len(fs) < 2 || fields[3] != "/" || !strings.HasPrefix(fs[1], "/dev/") {
			continue
		}
		switch fs[0] {
		case "ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs", "bcachefs":
		default:
			continue
		}
		mount := strings.NewReplacer(`\040`, " ", `\134`, `\`).Replace(fields[4])
		if seen[mount] || len(mount) > 256 || !strings.HasPrefix(mount, "/") || strings.Contains(mount, `\0`) {
			continue
		}
		seen[mount] = true
		mounts = append(mounts, mount)
		if len(mounts) == model.MaxDisks {
			break
		}
	}
	return mounts
}

func diskUsage() []model.Disk {
	data, _ := os.ReadFile("/proc/self/mountinfo")
	disks := []model.Disk{}
	for _, mount := range localMounts(string(data)) {
		var fs syscall.Statfs_t
		if syscall.Statfs(mount, &fs) != nil || fs.Blocks == 0 || fs.Bsize <= 0 || fs.Bfree > fs.Blocks || fs.Blocks > math.MaxInt64/uint64(fs.Bsize) {
			continue
		}
		// Negative available counts can wrap on filesystems running into their reserve.
		if fs.Bavail > fs.Bfree {
			fs.Bavail = 0
		}
		disks = append(disks, model.Disk{Mount: mount, Memory: model.Memory{Total: int64(fs.Blocks) * fs.Bsize, Used: int64(fs.Blocks-fs.Bfree) * fs.Bsize}, Available: int64(fs.Bavail) * fs.Bsize})
	}
	return disks
}

func gpuValue(text string, low, high float64) *float64 {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil || math.IsNaN(n) || n < low || n > high {
		return nil
	}
	return &n
}

func parseGPUs(data string) []model.GPU {
	r := csv.NewReader(strings.NewReader(data))
	r.TrimLeadingSpace = true
	r.FieldsPerRecord = 6
	var devices []model.GPU
	for len(devices) < model.MaxGPUs {
		row, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil
		}
		index, err := strconv.ParseUint(row[0], 10, 16)
		if err != nil {
			return nil
		}
		g := model.GPU{Index: int(index), Name: strings.TrimSpace(row[1]), Percent: gpuValue(row[2], 0, 100), Temperature: gpuValue(row[5], -100, 200)}
		used, total := gpuValue(row[3], 0, 1<<32), gpuValue(row[4], 1, 1<<32)
		if used != nil && total != nil && *used <= *total {
			g.Memory = &model.Memory{Used: int64(*used * 1048576), Total: int64(*total * 1048576)}
		}
		devices = append(devices, g)
	}
	return devices
}

func gpuFailure(output string, err error, timeout bool) string {
	text := strings.ToLower(output)
	switch {
	case timeout:
		return "timeout"
	case strings.Contains(text, "driver/library version mismatch"):
		return "version_mismatch"
	case errors.Is(err, os.ErrPermission), strings.Contains(text, "permission"), strings.Contains(text, "access denied"):
		return "permission_denied"
	case strings.Contains(text, "no devices were found"):
		return "no_device"
	case strings.Contains(text, "couldn't communicate"), strings.Contains(text, "driver not loaded"), strings.Contains(text, "failed to initialize nvml"):
		return "driver_unavailable"
	case err == nil:
		return "invalid_output"
	default:
		return "query_failed"
	}
}

func gpuUsage(ctx context.Context) ([]model.GPU, string, string) {
	if _, err := exec.LookPath("nvidia-smi"); err != nil {
		return []model.GPU{}, "unsupported", "smi_missing"
	}
	if _, err := os.Stat("/dev/nvidiactl"); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return []model.GPU{}, "unavailable", "permission_denied"
		}
		return []model.GPU{}, "unavailable", "device_hidden"
	}
	probe, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(probe, "nvidia-smi", "--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu", "--format=csv,noheader,nounits")
	cmd.WaitDelay = 250 * time.Millisecond
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	if err == nil {
		devices := parseGPUs(string(out))
		if (model.Metrics{GPUs: devices, GPUStatus: "ok"}).Valid() {
			return devices, "ok", ""
		}
	} else if exit, ok := err.(*exec.ExitError); ok {
		// NVML errors may be written to either stream. Ignore diagnostics
		// on a successful call so warnings cannot corrupt otherwise valid CSV.
		out = append(out, exit.Stderr...)
	}
	return []model.GPU{}, "unavailable", gpuFailure(string(out), err, probe.Err() == context.DeadlineExceeded)
}

// Sampling has its own request and loop. A slow GPU driver or an old server
// that lacks the metrics endpoint must never delay log collection.
func (c *Client) RunMetrics(ctx context.Context, once bool) {
	prev := readCPU()
	timer := time.NewTimer(250 * time.Millisecond)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		cur := readCPU()
		mem, _ := os.ReadFile("/proc/meminfo")
		sample := model.Metrics{CPU: cpuPercent(prev, cur), Memory: memoryUsage(string(mem)), Disks: diskUsage()}
		prev = cur
		sample.GPUs, sample.GPUStatus, sample.GPUReason = gpuUsage(ctx)
		job, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := c.post(job, "metrics", sample, nil)
		cancel()
		if err != nil && ctx.Err() == nil {
			log.Printf("Sistem ölçümleri gönderilemedi: %v", err)
		}
		if once {
			return
		}
		timer.Reset(10 * time.Second)
	}
}
