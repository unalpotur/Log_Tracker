//go:build linux

package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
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
	flag.Parse()
	token := os.Getenv("LOGSCOPE_TOKEN")
	os.Unsetenv("LOGSCOPE_TOKEN")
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
