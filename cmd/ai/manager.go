package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"logscope/internal/analysis"
)

type snapshot struct {
	selection           analysis.Selection
	state, device, uuid string
	pid                 int
	last                *analysis.Execution
}

// One worker at a time. Status readers see immutable snapshots even while
// loading a large GGUF or waiting for a response.
type manager struct {
	dir, settings     string
	op                sync.Mutex
	view              atomic.Pointer[snapshot]
	worker            runner
	lastUse, retryGPU time.Time
	hardware          func(context.Context, string) hardware
	vram              func(context.Context, int, string) *int64
	start             func(context.Context, string, string) (runner, error)
}

func newManager(model, stateDir string) (*manager, error) {
	m := &manager{dir: filepath.Dir(model), settings: filepath.Join(stateDir, "selection.json"), hardware: inspect, vram: usedVRAM, start: launch}
	pref := analysis.Selection{Mode: "auto", Model: filepath.Base(model), Version: 1}
	raw, err := os.ReadFile(m.settings)
	if err == nil {
		if json.Unmarshal(raw, &pref) != nil {
			return nil, errors.New("invalid selection file")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if !pref.Valid() {
		return nil, analysis.ErrSelection
	}
	m.view.Store(&snapshot{selection: pref, state: "idle"})
	return m, nil
}

func (m *manager) modelSize(name string) int64 {
	if !analysis.ValidModel(name) {
		return 0
	}
	f, err := os.OpenFile(filepath.Join(m.dir, name), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return 0
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	var head [4]byte
	if _, err = io.ReadFull(f, head[:]); err != nil || string(head[:]) != "GGUF" {
		return 0
	}
	return info.Size()
}

func (m *manager) status(ctx context.Context) analysis.Runtime {
	s := m.view.Load()
	r := analysis.Runtime{Selection: &s.selection, State: s.state, Device: s.device, Last: s.last}
	entries, _ := os.ReadDir(m.dir)
	found := false
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || len(r.Models) >= 128 && name != s.selection.Model {
			continue
		}
		if size := m.modelSize(name); size > 0 {
			r.Models = append(r.Models, analysis.LocalModel{
				Name: name, Bytes: size, MinAuto: minimum("auto", size), MinGPU: minimum("gpu", size),
			})
			if name == s.selection.Model {
				found = true
			}
		}
	}
	if !found {
		r.State = "missing"
	}
	r.GPU = m.hardware(ctx, s.uuid).gpu
	if s.pid > 0 {
		if ram := procMemory("/proc/"+strconv.Itoa(s.pid)+"/status", "VmRSS"); ram > 0 {
			r.RAM = &ram
		}
		if s.device == "gpu" {
			r.VRAM = m.vram(ctx, s.pid, s.uuid)
		}
	}
	return r
}

func (m *manager) save(selection analysis.Selection) error {
	if !m.op.TryLock() {
		return analysis.ErrConflict
	}
	defer m.op.Unlock()
	if !selection.Valid() || m.modelSize(selection.Model) == 0 {
		return analysis.ErrSelection
	}
	old := m.view.Load()
	if old.selection.Version != selection.Version {
		return analysis.ErrConflict
	}
	if old.selection == selection {
		return nil
	}
	selection.Version++
	f, err := os.CreateTemp(filepath.Dir(m.settings), ".selection-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(selection)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = os.Rename(f.Name(), m.settings); err != nil {
		return err
	}
	m.stop()
	m.retryGPU = time.Time{}
	m.view.Store(&snapshot{selection: selection, state: "idle"})
	return nil
}

func (m *manager) stop() {
	if m.worker != nil {
		m.worker.stop()
		m.worker = nil
	}
}

func (m *manager) expire(now time.Time) {
	if !m.op.TryLock() {
		return
	}
	defer m.op.Unlock()
	if m.worker == nil {
		return
	}
	if m.worker.alive() && now.Sub(m.lastUse) < 90*time.Second {
		return
	}
	s := m.view.Load()
	state := "idle"
	if !m.worker.alive() {
		state = "error"
	}
	m.stop()
	m.view.Store(&snapshot{selection: s.selection, state: state, last: s.last})
}

func (m *manager) infer(ctx context.Context, payload []byte) ([]byte, *analysis.Execution, error) {
	if !m.op.TryLock() {
		return nil, nil, analysis.ErrConflict
	}
	defer m.op.Unlock()
	started := time.Now()
	previous := m.view.Load()
	pref := previous.selection
	size := m.modelSize(pref.Model)
	if size == 0 {
		m.stop()
		m.view.Store(&snapshot{selection: pref, state: "missing"})
		return nil, nil, analysis.ErrSelection
	}
	m.view.Store(&snapshot{selection: pref, state: "busy", device: previous.device, pid: previous.pid, uuid: previous.uuid, last: previous.last})
	if m.worker != nil && !m.worker.alive() {
		m.stop()
	}
	h := m.hardware(ctx, previous.uuid)
	device, reason := choose(pref.Mode, size, h, m.worker != nil && previous.device == "gpu", started.Before(m.retryGPU))
	if previous.device != device {
		m.stop()
	}
	for {
		uuid := ""
		if device == "gpu" {
			uuid = h.uuid
		}
		data, err := m.attempt(ctx, payload, pref, size, h, uuid, device)
		if err == nil {
			m.lastUse = time.Now()
			info := &analysis.Execution{Model: pref.Model, Device: device, Fallback: reason, Duration: m.lastUse.Sub(started).Milliseconds()}
			m.view.Store(&snapshot{selection: pref, state: "ready", pid: m.worker.pid(), device: device, uuid: uuid, last: info})
			return data, info, nil
		}
		m.stop()
		if ctx.Err() != nil {
			m.view.Store(&snapshot{selection: pref, state: "idle", last: previous.last})
			return nil, nil, ctx.Err()
		}
		if device == "cpu" {
			m.view.Store(&snapshot{selection: pref, state: "error", last: previous.last})
			return nil, nil, err
		}
		// A failed CUDA startup or inference gets exactly one CPU retry.
		m.retryGPU = time.Now().Add(time.Minute)
		device, reason = "cpu", "cuda"
	}
}

func (m *manager) attempt(ctx context.Context, payload []byte, pref analysis.Selection, size int64, h hardware, uuid, device string) ([]byte, error) {
	if m.worker == nil {
		m.view.Store(&snapshot{selection: pref, state: "loading"})
		if device == "cpu" && h.available > 0 && h.available < size+1024*mib {
			return nil, errors.New("insufficient host memory")
		}
		w, err := m.start(ctx, filepath.Join(m.dir, pref.Model), uuid)
		if err != nil {
			return nil, err
		}
		m.worker = w
		// CUDA libraries can silently fall back to CPU. Confirm actual GPU memory
		// for this PID rather than assuming a visible card means offloading worked.
		if uuid != "" {
			used := m.vram(ctx, w.pid(), uuid)
			if used == nil || *used < size/2 {
				return nil, errors.New("CUDA offload not confirmed")
			}
		}
	}
	m.view.Store(&snapshot{selection: pref, state: "busy", device: device, uuid: uuid, pid: m.worker.pid()})
	return m.worker.answer(ctx, payload)
}
