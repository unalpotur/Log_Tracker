//go:build linux

package collector

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/ebitengine/purego"

	"logscope/internal/model"
)

// Only the short-lived probe loads libnvidia-ml. A wedged driver can then
// be timed out, and a driver upgrade is picked up on the next invocation.
// ABI: https://docs.nvidia.com/deploy/nvml-api/latest/api/group__nvmlDeviceQueries.html
type nvml struct {
	init     func() int32
	shutdown func() int32
	count    func(*uint32) int32
	handle   func(uint32, *uintptr) int32
	name     func(uintptr, *byte, uint32) int32
	usage    func(uintptr, *utilization) int32
	memory   func(uintptr, *deviceMemory) int32
	temp     func(uintptr, uint32, *uint32) int32
}

// Retain unused fields as padding to match the NVML C ABI.
type utilization struct{ gpu, _ uint32 }
type deviceMemory struct{ total, _, used uint64 } // nvmlMemory_t, not nvmlMemory_v2_t

type nvmlResult struct {
	GPUs   []model.GPU `json:"gpus,omitempty"`
	Reason string      `json:"reason,omitempty"`
}

// ProbeNVML writes only device measurements or a known diagnosis. An absent
// library or required symbol lets the parent fall back to nvidia-smi.
func ProbeNVML(w io.Writer) error {
	lib, err := purego.Dlopen("libnvidia-ml.so.1", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return err
	}
	defer purego.Dlclose(lib)
	var api nvml
	for name, fn := range map[string]any{
		"nvmlInit_v2":                   &api.init,
		"nvmlShutdown":                  &api.shutdown,
		"nvmlDeviceGetCount_v2":         &api.count,
		"nvmlDeviceGetHandleByIndex_v2": &api.handle,
		"nvmlDeviceGetName":             &api.name,
		"nvmlDeviceGetUtilizationRates": &api.usage,
		"nvmlDeviceGetMemoryInfo":       &api.memory,
		"nvmlDeviceGetTemperature":      &api.temp,
	} {
		addr, err := purego.Dlsym(lib, name)
		if err != nil {
			return err
		}
		purego.RegisterFunc(fn, addr)
	}
	return json.NewEncoder(w).Encode(api.query())
}

func nvmlError(code int32) nvmlResult {
	reason := "query_failed"
	switch code {
	case 4, 17: // NO_PERMISSION, OPERATING_SYSTEM
		reason = "permission_denied"
	case 6:
		reason = "no_device"
	case 9, 15: // DRIVER_NOT_LOADED, GPU_IS_LOST
		reason = "driver_unavailable"
	case 10:
		reason = "timeout"
	case 18: // LIB_RM_VERSION_MISMATCH
		reason = "version_mismatch"
	}
	return nvmlResult{Reason: reason}
}

func (n nvml) query() nvmlResult {
	if code := n.init(); code != 0 {
		return nvmlError(code)
	}
	defer n.shutdown()
	var count uint32
	if code := n.count(&count); code != 0 {
		return nvmlError(code)
	}
	result := nvmlResult{Reason: "no_device"}
	for i := uint32(0); i < min(count, model.MaxGPUs); i++ {
		var handle uintptr
		if code := n.handle(i, &handle); code != 0 {
			if len(result.GPUs) == 0 {
				result = nvmlError(code)
			}
			continue
		}
		var name [128]byte
		if code := n.name(handle, &name[0], uint32(len(name))); code != 0 {
			if len(result.GPUs) == 0 {
				result = nvmlError(code)
			}
			continue
		}
		g := model.GPU{Index: int(i), Name: strings.TrimSpace(string(bytes.TrimRight(name[:], "\x00")))}
		var u utilization
		if n.usage(handle, &u) == 0 && u.gpu <= 100 {
			g.Percent = new(float64(u.gpu))
		}
		var m deviceMemory
		if n.memory(handle, &m) == 0 && m.total > 0 && m.total < 1<<63 && m.used <= m.total {
			g.Memory = &model.Memory{Used: int64(m.used), Total: int64(m.total)}
		}
		var temp uint32
		if n.temp(handle, 0, &temp) == 0 && temp <= 200 {
			g.Temperature = new(float64(temp))
		}
		result.GPUs = append(result.GPUs, g)
		result.Reason = ""
	}
	return result
}
