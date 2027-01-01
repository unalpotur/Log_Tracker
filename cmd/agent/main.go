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
	kubePath := flag.String("kube-config", os.Getenv("LOGSCOPE_KUBE_CONFIG"), "Kubernetes okuma ayarları (JSON)")
	queueDir := flag.String("queue-dir", os.Getenv("LOGSCOPE_QUEUE_DIR"), "kalıcı kuyruk dizini (mutlak yol)")
	queueMiB := flag.Int64("queue-mib", 128, "şifreli paketler için sınır (8–4096 MiB)")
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
	var source collector.SourceReader = collector.Local{User: *user, NoDocker: *noDocker}
	clusterOnly := false
	if *kubePath != "" && !*check {
		if *queueDir == "" {
			log.Fatal("Kubernetes takibi için kalıcı kuyruk dizini gerekli")
		}
		reader, err := collector.OpenKubernetes(*kubePath, source)
		if err != nil {
			log.Fatal(err)
		}
		clusterOnly = reader.ClusterOnly()
		source = reader
	}
	c, err := collector.New(*addr, token, source)
	if err != nil {
		log.Fatal(err)
	}
	if !clusterOnly && !*check {
		if err = c.AllowFiles(os.Getenv("LOGSCOPE_LOG_FILES")); err != nil {
			log.Fatal(err)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if *check {
		if err := c.Check(ctx); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *queueDir != "" {
		if *queueMiB < 8 || *queueMiB > 4096 {
			log.Fatal("kuyruk sınırı 8–4096 MiB olmalı")
		}
		if err = c.EnableQueue(*queueDir, *queueMiB<<20); err != nil {
			log.Fatal(err)
		}
		defer c.Close()
	}
	_, gpuErr := os.Stat("/dev/nvidiactl")
	c.Access = fmt.Sprintf("%t,%t", !*noDocker && !clusterOnly, gpuErr == nil && !clusterOnly)
	// Read the running inode once, even when an upgrade has replaced the path.
	if exe, err := os.Open("/proc/self/exe"); err == nil {
		h := sha256.New()
		if _, err := io.Copy(h, exe); err == nil {
			c.Build = fmt.Sprintf("%s:%x:%s", runtime.GOARCH, h.Sum(nil), rand.Text())
		}
		exe.Close()
	}
	if !*once && !clusterOnly {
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
			if !clusterOnly {
				c.RunMetrics(ctx, true)
			}
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}
