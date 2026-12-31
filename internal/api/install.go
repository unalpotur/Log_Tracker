package api

import (
	"context"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"errors"
	"log"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"logscope/deploy"
	"logscope/internal/provision"
)

type installation struct {
	ID            string `json:"id"`
	Stage         string `json:"stage"`
	AgentID       int64  `json:"agentId,omitempty"`
	Error         string `json:"error,omitempty"`
	Services      int    `json:"services,omitempty"`
	Docker        int    `json:"dockers,omitempty"`
	started       time.Time
	auditID       int64
	kubeNamespace string
}

// SetInstallURL is called once before serving. The callback address is set by
// the operator, never inferred from a browser-supplied Host header.
func (s *Server) SetInstallURL(raw string, ca []byte) error {
	if raw == "" && len(ca) == 0 {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && u.Path != "/") || !regexp.MustCompile(`^[a-zA-Z0-9.:-]+$`).MatchString(u.Hostname()) {
		return errors.New("Merkez adresini https://makine:port biçiminde girin.")
	}
	if ip := net.ParseIP(u.Hostname()); ip != nil && (ip.IsLoopback() || ip.IsUnspecified()) || strings.EqualFold(u.Hostname(), "localhost") {
		return errors.New("Merkez adresi ajanların erişebileceği bir IP veya DNS adı olmalı.")
	}
	if port := u.Port(); port != "" && (number(port) < 1 || number(port) > 65535) {
		return errors.New("Geçersiz merkez portu.")
	}
	if !s.demo && !deploy.Available() {
		return errors.New("Ajan dosyaları eksik. scripts/build.sh ile derleyin.")
	}
	// Re-encode only X.509 public certificates. Never forward an arbitrary PEM file.
	for len(ca) > 0 {
		block, rest := pem.Decode(ca)
		if block == nil || block.Type != "CERTIFICATE" {
			return errors.New("Sadece açık CA sertifikaları kabul edilir.")
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil || !cert.IsCA {
			return errors.New("Geçerli bir CA sertifikası gerekli.")
		}
		s.agentCA = append(s.agentCA, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})...)
		ca = rest
	}
	s.publicURL = "https://" + u.Host
	return nil
}

func (s *Server) installOnly(w http.ResponseWriter, r *http.Request) bool {
	if s.demo || r.TLS == nil || s.publicURL == "" {
		fail(w, 403, "SSH kurulumu için merkez adresi tanımlanmış HTTPS yönetici panelini kullanın.")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 48<<10)
	return true
}

func (s *Server) hostKey(w http.ResponseWriter, r *http.Request) {
	if !s.installOnly(w, r) {
		return
	}
	var dst provision.Target
	if !parse(w, r, &dst) {
		return
	}
	if _, err := dst.Address(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if !s.allowInstallRequest() {
		fail(w, 429, "Çok sayıda istek gönderildi. Bir dakika sonra tekrar deneyin.")
		return
	}
	key, err := provision.Identify(r.Context(), dst)
	if err != nil {
		fail(w, 502, err.Error())
		return
	}
	respond(w, key)
}

func (s *Server) allowInstallRequest() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for len(s.installRequests) > 0 && now.Sub(s.installRequests[0]) > time.Minute {
		s.installRequests = s.installRequests[1:]
	}
	if len(s.installRequests) >= 12 {
		return false
	}
	s.installRequests = append(s.installRequests, now)
	return true
}

func (s *Server) install(w http.ResponseWriter, r *http.Request) {
	if !s.installOnly(w, r) {
		return
	}
	var req provision.Request
	if !parse(w, r, &req) {
		return
	}
	if err := req.Validate(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	if !s.allowInstallRequest() {
		fail(w, 429, "Çok sayıda istek gönderildi. Bir dakika sonra tekrar deneyin.")
		return
	}
	job := installation{ID: secret(), Stage: "connecting", started: time.Now()}
	if !s.reserveInstall(job) {
		fail(w, 409, "Başka bir kurulum veya bakım devam ediyor. Bittiğinde tekrar deneyin.")
		return
	}
	e := changeEvent(r, 0, net.ParseIP(req.IP).String(), "Docker "+onOff(req.Docker)+" · NVIDIA "+onOff(req.Nvidia))
	e.Outcome = "running"
	var err error
	job.auditID, err = e.insert(s.db)
	if failed(w, err) {
		s.releaseMaintenance(job.ID)
		return
	}
	go s.runInstall(job, req)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusAccepted)
	respond(w, job)
}

// One remote change at a time, including while waiting for the new inventory.
func (s *Server) reserveInstall(job installation) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.jobs == nil {
		s.jobs = make(map[string]installation)
	}
	for id, previous := range s.jobs {
		if previous.Stage != "failed" && previous.Stage != "ready" && previous.Stage != "pending" {
			return false
		}
		if time.Since(previous.started) > 15*time.Minute {
			delete(s.jobs, id)
		}
	}
	s.jobs[job.ID] = job
	return true
}

func (s *Server) installationStatus(w http.ResponseWriter, r *http.Request) {
	if !s.installOnly(w, r) {
		return
	}
	s.mu.Lock()
	job, ok := s.jobs[r.PathValue("id")]
	s.mu.Unlock()
	if !ok {
		fail(w, 404, "Kurulum kaydı bulunamadı. Ajanlar listesini kontrol edin.")
		return
	}
	respond(w, job)
}

func (s *Server) runInstall(job installation, req provision.Request) {
	defer func() {
		if err := finishAudit(s.db, job, job.Stage); err != nil {
			log.Print("Kurulum sonucu denetim günlüğüne yazılamadı.")
		}
	}()
	stage := func(state, reason string) {
		job.Stage = state
		job.Error = reason
		s.mu.Lock()
		s.jobs[job.ID] = job
		s.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	remote, err := provision.Open(ctx, req)
	if err != nil {
		stage("failed", err.Error())
		return
	}
	defer remote.Close()
	sudoPassword := req.PrivilegePassword()
	req.PrivateKey, req.Password, req.Passphrase, req.SudoPassword = "", "", "", ""
	stage("preparing", "")
	key := secret()
	bundle, err := deploy.Bundle(remote.Arch, s.publicURL, key, s.agentCA, req.Docker, req.Nvidia)
	if err != nil {
		stage("failed", "Linux ajan paketi hazırlanamadı.")
		return
	}
	name := req.IP
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		stage("failed", "Ajan kaydı oluşturulamadı.")
		return
	}
	defer tx.Rollback()
	err = tx.QueryRow("INSERT INTO agents(id,name,token_hash,ip) VALUES((SELECT max(agent_floor,coalesce((SELECT max(id) FROM agents),0))+1 FROM history_settings WHERE id=1),?,?,?) ON CONFLICT(name) DO NOTHING RETURNING id", name, digest(key), req.IP).Scan(&job.AgentID)
	if errors.Is(err, sql.ErrNoRows) {
		stage("failed", "Bu IP adıyla kayıtlı bir ajan var. Ajanlar listesini kontrol edin.")
		return
	}
	if err == nil {
		err = rememberTarget(tx, job.AgentID, req)
	}
	if err == nil {
		err = saveAccess(tx, job.AgentID, &req.Docker, nil)
	}
	if err != nil || tx.Commit() != nil {
		job.AgentID = 0
		stage("failed", "Ajan kaydı oluşturulamadı.")
		return
	}
	stage("installing", "")
	err = remote.Install(sudoPassword, bundle)
	sudoPassword = ""
	remote.Close()
	if err != nil && !errors.Is(err, provision.ErrUncertain) {
		// Never discard an existing or already connected machine.
		result, dbErr := s.db.Exec("DELETE FROM agents WHERE id=? AND token_hash=? AND last_seen=0", job.AgentID, digest(key))
		if dbErr == nil {
			if count, _ := result.RowsAffected(); count == 1 {
				job.AgentID = 0
				stage("failed", err.Error())
				return
			}
		}
	}
	stage("inventory", "")
	// A successful systemctl invocation alone is insufficient. A committed sync
	// must contain a service before the browser opens this agent.
	deadline := time.Now().Add(40 * time.Second)
	for {
		var last int64
		err = s.db.QueryRow(`SELECT last_seen,
          (SELECT count(*) FROM sources WHERE agent_id=a.id AND present=1 AND kind='service'),
          (SELECT count(*) FROM sources WHERE agent_id=a.id AND present=1 AND kind='docker')
          FROM agents a WHERE id=?`, job.AgentID).Scan(&last, &job.Services, &job.Docker)
		if err == nil && last > 0 && job.Services > 0 {
			stage("ready", "")
			return
		}
		if time.Now().After(deadline) || err != nil || ctx.Err() != nil {
			stage("pending", "Servis listesi henüz gelmedi. Ajan kaydı korundu. Makinede logscope-agent günlüğünü ve merkez bağlantısını kontrol edin.")
			return
		}
		time.Sleep(time.Second)
	}
}
