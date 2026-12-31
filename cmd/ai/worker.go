package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
)

type runner interface {
	pid() int
	alive() bool
	stop()
	answer(context.Context, []byte) ([]byte, error)
}

type worker struct {
	cmd    *exec.Cmd
	done   chan struct{}
	client *http.Client
	dir    string
}

func (w *worker) pid() int { return w.cmd.Process.Pid }
func (w *worker) alive() bool {
	select {
	case <-w.done:
		return false
	default:
		return true
	}
}

func (w *worker) stop() {
	if w.alive() {
		w.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-w.done:
		case <-time.After(time.Second):
			w.cmd.Process.Kill()
			<-w.done
		}
	}
	w.client.CloseIdleConnections()
	os.RemoveAll(w.dir)
}

func launch(ctx context.Context, model, uuid string) (runner, error) {
	bin := os.Getenv("LLAMA_SERVER")
	if bin == "" {
		bin = "llama-server"
	}
	dir, err := os.MkdirTemp("", "logscope-inference-")
	if err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "llama.sock")
	args := []string{"--model", model, "--alias", "logscope", "--host", socket, "--offline", "--no-webui", "--no-mmproj", "--threads", "4", "--ctx-size", "4096", "--parallel", "1", "--reasoning", "off", "--no-cache-prompt", "--log-disable"}
	if uuid == "" {
		args = append(args, "--device", "none", "--gpu-layers", "0")
	} else {
		// Isolate one GPU even on a multi-card host. Do not silently split to CPU.
		args = append(args, "--device", "CUDA0", "--gpu-layers", "99", "--split-mode", "none", "--fit", "off")
	}
	cmd := exec.Command(bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGKILL}
	// Forward only runtime paths, never tokens, API keys or LLAMA_ARG_* overrides.
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "CUDA_VISIBLE_DEVICES=" + uuid, "HOME=" + dir}
	if ld := os.Getenv("LD_LIBRARY_PATH"); ld != "" {
		cmd.Env = append(cmd.Env, "LD_LIBRARY_PATH="+ld)
	}
	if err := cmd.Start(); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	w := &worker{cmd: cmd, dir: dir, done: make(chan struct{}), client: &http.Client{
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		}},
	}}
	go func() { cmd.Wait(); close(w.done) }()
	// The model survives a single request but startup is bounded and cancellable.
	startCtx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-startCtx.Done():
			w.stop()
			return nil, startCtx.Err()
		case <-w.done:
			w.stop()
			return nil, errors.New("model failed to start")
		case <-tick.C:
			req, _ := http.NewRequestWithContext(startCtx, "GET", "http://localhost/health", nil)
			res, err := w.client.Do(req)
			if err == nil {
				res.Body.Close()
				if res.StatusCode == http.StatusOK {
					return w, nil
				}
			}
		}
	}
}

func (w *worker) answer(ctx context.Context, payload []byte) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "POST", "http://localhost/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := w.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, errors.New("inference failed")
	}
	const limit = 32 << 10
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(b) > limit || len(b) == 0 {
		return nil, errors.New("invalid response")
	}
	return b, nil
}
