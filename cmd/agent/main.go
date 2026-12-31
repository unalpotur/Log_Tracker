//go:build linux

package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"logscope/internal/collector"
)

func main() {
	addr := flag.String("server", os.Getenv("LOGSCOPE_SERVER"), "merkez URL'si")
	user := flag.Bool("user", false, "yalnızca oturum kullanıcısına ait systemd servisleri")
	noDocker := flag.Bool("no-docker", os.Getenv("LOGSCOPE_DOCKER") == "0", "Docker envanterini devre dışı bırak")
	once := flag.Bool("once", false, "bir eşitleme turundan sonra çık")
	check := flag.Bool("check", false, "kurulum öncesinde merkez bağlantısını doğrula")
	nvml := flag.Bool("nvml-probe", false, "NVML ölçümünü bir kez al ve çık")
	flag.Parse()
	token := os.Getenv("LOGSCOPE_TOKEN")
	os.Unsetenv("LOGSCOPE_TOKEN")
	if *nvml {
		if collector.ProbeNVML(os.Stdout) != nil {
			os.Exit(1)
		}
		return
	}
	c, err := collector.New(*addr, token, collector.Local{User: *user, NoDocker: *noDocker})
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if *check {
		if err := c.Check(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}
	_, gpuErr := os.Stat("/dev/nvidiactl")
	c.Access = fmt.Sprintf("%t,%t", !*noDocker, gpuErr == nil)
	// Read the running inode once, even when an upgrade has replaced the path.
	if exe, err := os.Open("/proc/self/exe"); err == nil {
		h := sha256.New()
		if _, err := io.Copy(h, exe); err == nil {
			c.Build = fmt.Sprintf("%s:%x:%s", runtime.GOARCH, h.Sum(nil), rand.Text())
		}
		exe.Close()
	}
	if !*once {
		go c.RunMetrics(ctx, false)
	}
	for {
		err = c.Once(ctx)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			if *once {
				log.Fatal(err)
			}
			log.Printf("Eşitleme başarısız: %v", err)
		}
		if *once {
			c.RunMetrics(ctx, true)
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
