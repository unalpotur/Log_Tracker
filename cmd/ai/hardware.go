package main

import (
	"context"
	"encoding/csv"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"logscope/internal/analysis"
)

const mib = 1 << 20

type hardware struct {
	gpu       *analysis.Card
	uuid      string
	available int64
}

func procMemory(path, key string) int64 {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, key+":") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 3 && fields[2] == "kB" {
			n, _ := strconv.ParseInt(fields[1], 10, 64)
			return n * 1024
		}
	}
	return 0
}

// Only query the central host. Agent measurements describe unrelated GPUs.
func smi(ctx context.Context, query string) [][]string {
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	out, err := exec.CommandContext(ctx, "nvidia-smi", query, "--format=csv,noheader,nounits").Output()
	if err != nil {
		return nil
	}
	reader := csv.NewReader(strings.NewReader(string(out)))
	reader.TrimLeadingSpace = true
	rows, err := reader.ReadAll()
	if err != nil {
		return nil
	}
	return rows
}

func inspect(ctx context.Context, activeUUID string) hardware {
	h := hardware{available: procMemory("/proc/meminfo", "MemAvailable")}
	visible, limited := os.LookupEnv("CUDA_VISIBLE_DEVICES")
	for _, r := range smi(ctx, "--query-gpu=index,uuid,name,memory.total,memory.free") {
		if len(r) != 5 || !strings.HasPrefix(r[1], "GPU-") || activeUUID != "" && r[1] != activeUUID {
			continue
		}
		if limited {
			allowed := false
			for _, id := range strings.Split(visible, ",") {
				if strings.TrimSpace(id) == r[0] || strings.TrimSpace(id) == r[1] {
					allowed = true
				}
			}
			if !allowed {
				continue
			}
		}
		total, e1 := strconv.ParseInt(r[3], 10, 32)
		free, e2 := strconv.ParseInt(r[4], 10, 32)
		if e1 != nil || e2 != nil || total <= 0 || free < 0 || free > total || h.gpu != nil && free*mib <= h.gpu.Free {
			continue
		}
		h.gpu = &analysis.Card{Name: r[2], Total: total * mib, Free: free * mib}
		h.uuid = r[1]
	}
	return h
}

func usedVRAM(ctx context.Context, pid int, uuid string) *int64 {
	for _, r := range smi(ctx, "--query-compute-apps=pid,used_gpu_memory,gpu_uuid") {
		if len(r) != 3 || r[0] != strconv.Itoa(pid) || r[2] != uuid {
			continue
		}
		n, err := strconv.ParseInt(r[1], 10, 32)
		if err == nil && n >= 0 {
			return new(n * mib)
		}
	}
	return nil
}

// Reserve space for buffers and other workloads, with extra margin in auto mode.
func minimum(mode string, bytes int64) int64 {
	if mode == "auto" {
		return bytes + 1536*mib
	}
	return bytes + 1024*mib
}

func choose(mode string, bytes int64, h hardware, resident, cooling bool) (device, reason string) {
	if mode == "cpu" {
		return "cpu", ""
	}
	if h.gpu == nil {
		return "cpu", "no_gpu"
	}
	if cooling {
		return "cpu", "cuda"
	}
	required := minimum(mode, bytes)
	// Do not count weights twice once they are resident.
	if resident {
		required = 512 * mib
	}
	if h.gpu.Free < required {
		return "cpu", "memory"
	}
	return "gpu", ""
}
