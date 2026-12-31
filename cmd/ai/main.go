// logscope-ai manages a single local llama.cpp process on a private Unix socket.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"logscope/internal/analysis"
)

func (m *manager) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, `{"status":"ok"}`) })
	mux.HandleFunc("GET /logscope/runtime", m.runtime)
	mux.HandleFunc("PUT /logscope/runtime", m.runtime)
	mux.HandleFunc("POST /v1/chat/completions", m.complete)
	return mux
}

func (m *manager) runtime(w http.ResponseWriter, r *http.Request) {
	if r.Method == "PUT" {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		var selection analysis.Selection
		if dec.Decode(&selection) != nil || dec.Decode(&struct{}{}) != io.EOF {
			w.WriteHeader(400)
			return
		}
		switch err := m.save(selection); err {
		case nil:
		case analysis.ErrSelection:
			w.WriteHeader(400)
			return
		case analysis.ErrConflict:
			w.WriteHeader(409)
			return
		default:
			w.WriteHeader(503)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(m.status(r.Context()))
}

func (m *manager) complete(w http.ResponseWriter, r *http.Request) {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil || !json.Valid(data) {
		w.WriteHeader(400)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	out, info, err := m.infer(ctx, data)
	if err != nil {
		if errors.Is(err, analysis.ErrConflict) {
			w.WriteHeader(409)
		} else {
			w.WriteHeader(503)
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Logscope-Device", info.Device)
	w.Header().Set("X-Logscope-Model", info.Model)
	if info.Fallback != "" {
		w.Header().Set("X-Logscope-Fallback", info.Fallback)
	}
	w.Write(out)
}

func main() {
	model := flag.String("model", "", "default GGUF")
	socket := flag.String("socket", "", "private Unix socket")
	state := flag.String("state", "", "private settings directory")
	flag.Parse()
	syscall.Umask(0077)
	if *state == "" {
		*state = filepath.Dir(*socket)
	}
	for _, dir := range []string{filepath.Dir(*socket), *state} {
		info, err := os.Lstat(dir)
		if err != nil || !filepath.IsAbs(dir) || !info.IsDir() || info.Mode().Perm() != 0700 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
			log.Fatal("Soket ve ayar dizinleri özel olmalı (0700).")
		}
	}
	if !filepath.IsAbs(*model) {
		log.Fatal("Mutlak model yolu gerekli.")
	}
	m, err := newManager(*model, *state)
	if err != nil {
		log.Fatal(err)
	}
	listener, err := net.Listen("unix", *socket)
	if err != nil {
		log.Fatal(err)
	}
	defer listener.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer cancel()
	srv := http.Server{Handler: m.handler(), ReadTimeout: 5 * time.Second, WriteTimeout: 37 * time.Second, IdleTimeout: 15 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	defer func() { m.op.Lock(); m.stop(); m.op.Unlock() }()
	for {
		select {
		case <-ctx.Done():
			srv.Close()
			return
		case err := <-done:
			log.Print(err)
			return
		case now := <-ticker.C:
			m.expire(now)
		}
	}
}
