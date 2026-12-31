package main

import (
	"context"
	"encoding/json"
	"errors"
	"logscope/internal/analysis"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeWorker struct {
	stopped bool
	fail    bool
	wait    chan struct{}
}

func (f *fakeWorker) pid() int    { return os.Getpid() }
func (f *fakeWorker) alive() bool { return !f.stopped }
func (f *fakeWorker) stop()       { f.stopped = true }
func (f *fakeWorker) answer(ctx context.Context, _ []byte) ([]byte, error) {
	if f.wait != nil {
		close(f.wait)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if f.fail {
		return nil, errors.New("out of memory")
	}
	return []byte(`{"choices":[]}`), nil
}

func testManager(t *testing.T) (*manager, *hardware) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"small.gguf", "large.gguf", "readme.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("GGUFtest"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m, err := newManager(filepath.Join(dir, "small.gguf"), dir)
	if err != nil {
		t.Fatal(err)
	}
	h := &hardware{gpu: &analysis.Card{Name: "CUDA test card", Total: 6144 * mib, Free: 4500 * mib}, uuid: "GPU-test", available: 8192 * mib}
	m.hardware = func(context.Context, string) hardware { return *h }
	m.vram = func(context.Context, int, string) *int64 { return new(int64(1300 * mib)) }
	m.start = func(context.Context, string, string) (runner, error) { return &fakeWorker{}, nil }
	return m, h
}
func run(t *testing.T, m *manager, device, reason string) {
	t.Helper()
	_, info, err := m.infer(t.Context(), []byte("{}"))
	if err != nil || info == nil || info.Device != device || info.Fallback != reason {
		t.Fatalf("wanted %s/%s: %+v %v", device, reason, info, err)
	}
}
func TestDeviceChoiceAndIdle(t *testing.T) {
	m, h := testManager(t)
	run(t, m, "gpu", "")
	first := m.worker
	if r := m.status(t.Context()); r.Device != "gpu" || r.VRAM == nil || *r.VRAM != 1300*mib || r.RAM == nil || *r.RAM == 0 {
		t.Fatal(r)
	}
	h.gpu.Free = 720 * mib
	run(t, m, "gpu", "")
	if first != m.worker {
		t.Fatal("resident model counted twice")
	}
	h.gpu.Free = 510 * mib
	run(t, m, "cpu", "memory")
	if first.alive() {
		t.Fatal("GPU worker was not stopped")
	}
	h.gpu.Free = 1200 * mib
	run(t, m, "cpu", "memory")
	if err := m.save(analysis.Selection{Mode: "gpu", Model: "small.gguf", Version: 1}); err != nil {
		t.Fatal(err)
	}
	run(t, m, "gpu", "")
	m.expire(m.lastUse.Add(89 * time.Second))
	if m.worker == nil {
		t.Fatal("premature idle")
	}
	m.expire(m.lastUse.Add(90 * time.Second))
	if r := m.status(t.Context()); m.worker != nil || r.State != "idle" || r.VRAM != nil || r.RAM != nil || r.Last.Device != "gpu" {
		t.Fatal(r)
	}
	h.gpu.Free = 800 * mib
	run(t, m, "cpu", "memory")
	h.gpu.Free = 4096 * mib
	run(t, m, "gpu", "")
	h.gpu = nil
	run(t, m, "cpu", "no_gpu")
	if err := m.save(analysis.Selection{Mode: "cpu", Model: "large.gguf", Version: 2}); err != nil {
		t.Fatal(err)
	}
	run(t, m, "cpu", "")
}

func TestCUDAFailureAndRecovery(t *testing.T) {
	for _, scenario := range []string{"launch", "inference", "not-offloaded"} {
		t.Run(scenario, func(t *testing.T) {
			m, _ := testManager(t)
			var starts []string
			m.start = func(_ context.Context, _ string, gpu string) (runner, error) {
				starts = append(starts, gpu)
				if gpu != "" && scenario == "launch" {
					return nil, errors.New("CUDA error")
				}
				return &fakeWorker{fail: gpu != "" && scenario == "inference"}, nil
			}
			if scenario == "not-offloaded" {
				m.vram = func(context.Context, int, string) *int64 { return nil }
			}
			run(t, m, "cpu", "cuda")
			run(t, m, "cpu", "cuda")
			if len(starts) != 2 || starts[0] != "GPU-test" || starts[1] != "" {
				t.Fatal(starts)
			}
			m.retryGPU = time.Now().Add(-time.Second)
			m.start = func(context.Context, string, string) (runner, error) { return &fakeWorker{}, nil }
			m.vram = func(context.Context, int, string) *int64 { return new(int64(mib)) }
			run(t, m, "gpu", "")
		})
	}
}

func TestSettingsValidationAndPersistence(t *testing.T) {
	m, h := testManager(t)
	if err := os.Symlink("small.gguf", filepath.Join(m.dir, "link.gguf")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.dir, "invalid.gguf"), []byte("not a model"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := m.status(t.Context()); len(got.Models) != 2 || got.State != "idle" {
		t.Fatal(got)
	}
	for _, bad := range []string{"link.gguf", "invalid.gguf", "../small.gguf", "a/../large.gguf", "absent.gguf", "--model.gguf", "https://x/m.gguf", "model.sock"} {
		if m.save(analysis.Selection{Mode: "cpu", Model: bad, Version: 1}) != analysis.ErrSelection {
			t.Error(bad)
		}
	}
	handler := m.handler()
	req := func(body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPut, "/logscope/runtime", strings.NewReader(body)))
		return w
	}
	if r := req(`{"mode":"cpu","model":"small.gguf","version":1,"args":["--host"]}`); r.Code != 400 {
		t.Fatal(r.Code)
	}
	body := `{"mode":"cpu","model":"large.gguf","version":1}`
	r := req(body)
	var saved analysis.Runtime
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &saved) != nil || saved.Selection.Version != 2 || saved.Selection.Model != "large.gguf" {
		t.Fatal(r.Body)
	}
	if r := req(body); r.Code != 409 {
		t.Fatal(r.Code)
	}
	if b, err := os.Stat(m.settings); err != nil || b.Mode().Perm() != 0600 {
		t.Fatal(b, err)
	}
	restored, err := newManager(filepath.Join(m.dir, "small.gguf"), m.dir)
	if err != nil || restored.view.Load().selection != *saved.Selection {
		t.Fatal("lost choice", err)
	}
	h.available = 512 * mib
	if _, _, err = m.infer(t.Context(), nil); err == nil || m.worker != nil {
		t.Fatal("insufficient RAM")
	}
	if err := os.Remove(filepath.Join(m.dir, "large.gguf")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.infer(t.Context(), nil); err != analysis.ErrSelection || m.status(t.Context()).State != "missing" {
		t.Fatal("missing model accepted")
	}
}

func TestBusyAndCancel(t *testing.T) {
	m, _ := testManager(t)
	waiting := make(chan struct{})
	m.start = func(context.Context, string, string) (runner, error) { return &fakeWorker{wait: waiting}, nil }
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, _, err := m.infer(ctx, nil); done <- err }()
	select {
	case <-waiting:
	case <-time.After(time.Second):
		t.Fatal("not started")
	}
	if _, _, err := m.infer(t.Context(), nil); err != analysis.ErrConflict {
		t.Fatal(err)
	}
	if err := m.save(analysis.Selection{Mode: "cpu", Model: "large.gguf", Version: 1}); err != analysis.ErrConflict {
		t.Fatal(err)
	}
	if s := m.status(t.Context()); s.State != "busy" || s.Device != "gpu" {
		t.Fatal(s)
	}
	m.expire(time.Now().Add(time.Hour))
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || m.worker != nil || m.view.Load().state != "idle" {
		t.Fatal(err)
	}
}

func TestGPUAccounting(t *testing.T) {
	dir := t.TempDir()
	script := `#!/bin/sh
case "$1" in
  --query-gpu=*) printf '%s\n' '0, GPU-A, Small, 4096, 400' '1, GPU-B, Large, 8192, 7600' '2, GPU-C, Unsupported, N/A, 9000' ;;
  --query-compute-apps=*) printf '%s\n' '12, 300, GPU-A' '18, 1000, GPU-B' '12, 1440, GPU-B' ;;
  *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "nvidia-smi"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("CUDA_VISIBLE_DEVICES", "0,GPU-B")
	if h := inspect(t.Context(), ""); h.uuid != "GPU-B" || h.gpu.Free != 7600*mib || h.gpu.Total != 8192*mib {
		t.Fatal(h)
	}
	if h := inspect(t.Context(), "GPU-A"); h.uuid != "GPU-A" {
		t.Fatal(h)
	}
	if mem := usedVRAM(t.Context(), 12, "GPU-B"); mem == nil || *mem != 1440*mib {
		t.Fatal("wrong worker memory", mem)
	}
	if mem := usedVRAM(t.Context(), 29, "GPU-B"); mem != nil {
		t.Fatal("unavailable was treated as data")
	}
	t.Setenv("CUDA_VISIBLE_DEVICES", "0")
	if h := inspect(t.Context(), ""); h.uuid != "GPU-A" {
		t.Fatal(h)
	}
	t.Setenv("CUDA_VISIBLE_DEVICES", "")
	if h := inspect(t.Context(), ""); h.gpu != nil {
		t.Fatal("ignored GPU visibility")
	}
}

func TestRuntimeHeadersAndStatus(t *testing.T) {
	m, _ := testManager(t)
	call := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		m.handler().ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader("{}")))
		return w
	}
	res := call()
	if res.Code != 200 || res.Header().Get("X-Logscope-Device") != "gpu" || res.Header().Get("X-Logscope-Model") != "small.gguf" {
		t.Fatal(res)
	}
	m.worker.(*fakeWorker).fail = true
	res = call()
	if res.Code != 200 || res.Header().Get("X-Logscope-Device") != "cpu" || res.Header().Get("X-Logscope-Fallback") != "cuda" {
		t.Fatal(res)
	}
	m.worker.(*fakeWorker).fail = true
	if res = call(); res.Code != 503 || m.view.Load().state != "error" {
		t.Fatal("CPU failure should return to rules", res)
	}
}
