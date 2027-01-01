package main

import (
	"context"
	"crypto/tls"
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"logscope/internal/api"
	"logscope/web"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "dinleme adresi")
	path := flag.String("db", "logscope.db", "merkezi SQLite dosyası")
	cert := flag.String("tls-cert", "", "PEM sertifika zinciri")
	key := flag.String("tls-key", "", "PEM özel anahtar")
	demo := flag.Bool("demo", false, "parolasız, geçici örnek veriler")
	publicURL := flag.String("public-url", os.Getenv("LOGSCOPE_PUBLIC_URL"), "Ajanların erişebildiği HTTPS adresi")
	caFile := flag.String("agent-ca", os.Getenv("LOGSCOPE_AGENT_CA"), "Ajana iletilecek açık HTTPS CA sertifikası")
	keep := flag.Int("keep-backups", 0, "yalnız otomatik yedek dizininde saklanacak doğrulanmış kopya sayısı")
	backup := flag.String("backup", "", "doğrulanmış SQLite yedeği için yeni dosya veya mevcut dizin")
	resetMFA := flag.String("reset-mfa", "", "merkez kapalıyken iki adımlı doğrulaması sıfırlanacak kullanıcı")
	confirmMFA := flag.String("confirm-reset-mfa", "", "sıfırlamayı onaylamak için aynı kullanıcı adını tekrarlayın")
	flag.Parse()
	if requested, err := mfaResetRequested(flag.CommandLine); err != nil {
		log.Fatal(err)
	} else if requested {
		syscall.Umask(0077)
		if err = api.ResetMFAOffline(*path, *resetMFA, *confirmMFA); err != nil {
			log.Fatal(err)
		}
		log.Print("İki adımlı doğrulama sıfırlandı. Merkez açılınca mevcut parolayla giriş yapıp doğrulamayı yeniden kurun.")
		return
	}
	if *keep != 0 && *backup == "" {
		log.Fatal("-keep-backups için -backup DİZİN gerekli.")
	}
	if *backup != "" {
		if *demo {
			log.Fatal("demo yedeklenemez")
		}
		syscall.Umask(0077)
		var name string
		var err error
		if *keep != 0 {
			name, err = dailyBackup(*path, *backup, *keep)
		} else {
			name, err = backupDatabase(*path, *backup)
		}
		if err != nil {
			log.Fatal(err)
		}
		log.Printf("SQLite yedeği doğrulandı %s", name)
		return
	}
	if !*demo && *publicURL != "" && *cert == "" {
		log.Fatal("SSH kurulumu için HTTPS gerekli")
	}
	host, _, err := net.SplitHostPort(*addr)
	if err != nil {
		log.Fatal(err)
	}
	if (*cert == "") != (*key == "") {
		log.Fatal("TLS için sertifika ve anahtar birlikte gerekli")
	}
	if !net.ParseIP(host).IsLoopback() {
		if !*demo && *cert == "" {
			log.Fatal("Gerçek verilerle ağ erişimi için TLS yapılandırın.")
		}
		if *demo {
			log.Print("Demo ağdan parolasız erişime açık. Yalnızca geçici örnek veriler kullanılır.")
		}
	}
	syscall.Umask(0077)
	ui := web.Files()
	if _, err := ui.Open("index.html"); err != nil {
		log.Fatal("Önce web panelini derleyin: npm --prefix web run build")
	}
	s, err := api.Open(*path, os.Getenv("LOGSCOPE_PASSWORD"), *demo)
	if err != nil {
		log.Fatal(err)
	}
	defer s.Close()
	var ca []byte
	if *caFile != "" {
		ca, err = os.ReadFile(*caFile)
		if err != nil {
			log.Fatal(err)
		}
	}
	if err = s.SetInstallURL(*publicURL, ca); err != nil {
		log.Fatal(err)
	}
	server := &http.Server{Addr: *addr, Handler: s.Handler(ui), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 40 * time.Second, IdleTimeout: 60 * time.Second}
	server.RegisterOnShutdown(s.StopStreams)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	var workers sync.WaitGroup
	workers.Go(func() { s.RunNotifications(ctx) })
	workers.Go(func() { s.RunHealth(ctx) })
	workers.Go(func() { s.RunRetention(ctx) })
	workers.Go(func() { s.RunPurges(ctx) })
	if *demo {
		workers.Go(func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case t := <-ticker.C:
					if err := s.DemoTick(t); err != nil {
						log.Printf("Demo: %v", err)
					}
				}
			}
		})
	}
	done := make(chan struct{})
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		server.Shutdown(shutdown)
		close(done)
	}()
	scheme := "http"
	if *cert != "" {
		scheme = "https"
	}
	network := "tcp"
	if net.ParseIP(host).To4() != nil {
		// An explicit IPv4 wildcard must not also open an IPv6 listener.
		network = "tcp4"
	}
	listener, err := net.Listen(network, *addr)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Logscope %s://%s (demo=%t)", scheme, listener.Addr(), *demo)
	if *cert != "" {
		loader, errLoad := certificateLoader(*cert, *key, 10*time.Second)
		if errLoad != nil {
			log.Fatal(errLoad)
		}
		server.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: loader}
		err = server.ServeTLS(listener, "", "")
	} else {
		err = server.Serve(listener)
	}
	if !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
	workers.Wait()
}

// Even a reset with empty arguments must never start the server or act on
// the default database. Only the three recovery flags may be supplied.
func mfaResetRequested(fs *flag.FlagSet) (bool, error) {
	var db, reset, confirm, other bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "db":
			db = true
		case "reset-mfa":
			reset = true
		case "confirm-reset-mfa":
			confirm = true
		default:
			other = true
		}
	})
	if !reset && !confirm {
		return false, nil
	}
	if !db || !reset || !confirm || other || fs.NArg() != 0 {
		return false, errors.New("Yalnızca -db DOSYA -reset-mfa KULLANICI -confirm-reset-mfa KULLANICI seçeneklerini kullanın.")
	}
	return true, nil
}
