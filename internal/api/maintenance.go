package api

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"logscope/deploy"
	"logscope/internal/provision"
)

// A removal or key rotation can commit while we are reading the request body.
// Check the token again inside the same transaction that writes agent data.
func validAgentTx(w http.ResponseWriter, r *http.Request, tx *sql.Tx, id int64) bool {
	var ok bool
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if failed(w, tx.QueryRow("SELECT EXISTS(SELECT 1 FROM agents WHERE id=? AND token_hash=?)", id, digest(token)).Scan(&ok)) {
		return false
	}
	if !ok {
		fail(w, 401, "Ajan anahtarı geçersiz.")
	}
	return ok
}

var buildHeader = regexp.MustCompile(`^(amd64|arm64):([a-f0-9]{64}):([a-zA-Z0-9_-]{16,64})$`)

func recordBuild(tx *sql.Tx, id int64, raw string, at int64) error {
	var arch, build, instance string
	if fields := buildHeader.FindStringSubmatch(raw); fields != nil {
		arch, build, instance = fields[1], fields[2], fields[3]
	}
	_, err := tx.Exec(`INSERT INTO agent_state(agent_id,arch,build,instance,synced) VALUES(?,?,?,?,?)
 ON CONFLICT(agent_id) DO UPDATE SET arch=excluded.arch,build=excluded.build,instance=excluded.instance,synced=excluded.synced`, id, arch, build, instance, at)
	return err
}

func rememberTarget(tx *sql.Tx, id int64, req provision.Request) error {
	port := req.Port
	if port == 0 {
		port = 22
	}
	_, err := tx.Exec(`INSERT INTO agent_state(agent_id,ssh_ip,ssh_port,fingerprint) VALUES(?,?,?,?)
 ON CONFLICT(agent_id) DO UPDATE SET ssh_ip=excluded.ssh_ip,ssh_port=excluded.ssh_port,fingerprint=excluded.fingerprint`, id, req.IP, port, req.Fingerprint)
	return err
}

type maintenanceJob struct {
	ID       string `json:"id"`
	Action   string `json:"action"`
	Stage    string `json:"stage"`
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
	Error    string `json:"error,omitempty"`
}

type maintenanceTarget struct {
	provision.Target
	Fingerprint    string           `json:"fingerprint"`
	Arch           string           `json:"arch"`
	Build          string           `json:"build"`
	Bundle         string           `json:"bundle"`
	Synced         int64            `json:"synced"`
	Removed        int64            `json:"removedAt"`
	Docker         *bool            `json:"docker"`
	Nvidia         *bool            `json:"nvidia"`
	KubeNamespace  string           `json:"kubeNamespace,omitempty"`
	KubeReported   bool             `json:"kubeReported"`
	Jobs           []maintenanceJob `json:"jobs"`
	name, instance string
	last           int64
	tokenHash      []byte
}

func loadTarget(tx *sql.Tx, id int64) (maintenanceTarget, error) {
	var t maintenanceTarget
	err := tx.QueryRow(`SELECT a.name,a.token_hash,a.last_seen,coalesce(s.ssh_ip,''),coalesce(s.ssh_port,22),coalesce(s.fingerprint,''),
 coalesce(s.arch,''),coalesce(s.build,''),coalesce(s.instance,''),coalesce(s.synced,0),coalesce(s.removed,0),p.docker,p.nvidia,
 coalesce((SELECT namespace FROM managed_kube_access WHERE agent_id=a.id),''),
 EXISTS(SELECT 1 FROM kube_clusters WHERE agent_id=a.id)
 FROM agents a LEFT JOIN agent_state s ON s.agent_id=a.id LEFT JOIN agent_access p ON p.agent_id=a.id WHERE a.id=?`, id).Scan(&t.name, &t.tokenHash, &t.last, &t.IP, &t.Port, &t.Fingerprint, &t.Arch, &t.Build, &t.instance, &t.Synced, &t.Removed, &t.Docker, &t.Nvidia, &t.KubeNamespace, &t.KubeReported)
	// For older SSH installations the administrator used the IP as the name.
	// Never autofill an SSH destination using an agent-controlled inventory IP.
	if t.IP == "" && net.ParseIP(t.name) != nil {
		t.IP = t.name
	}
	t.Bundle = deploy.Build(t.Arch)
	return t, err
}

func (s *Server) maintenanceInfo(w http.ResponseWriter, r *http.Request) {
	id := number(r.PathValue("id"))
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	t, err := loadTarget(tx, id)
	if failed(w, err) {
		return
	}
	rows, err := tx.Query(`SELECT id,action,stage,started,finished,error FROM agent_jobs WHERE agent_id=? ORDER BY started DESC,rowid DESC LIMIT 10`, id)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	t.Jobs = []maintenanceJob{}
	for rows.Next() {
		var j maintenanceJob
		if failed(w, rows.Scan(&j.ID, &j.Action, &j.Stage, &j.Started, &j.Finished, &j.Error)) {
			return
		}
		t.Jobs = append(t.Jobs, j)
	}
	if !failed(w, rows.Err()) && !failed(w, tx.Commit()) {
		respond(w, t)
	}
}

type maintenanceRequest struct {
	ExpectedBuild  string `json:"expectedBuild"`
	ExpectedBundle string `json:"expectedBundle"`
	Namespace      string `json:"namespace"`
	provision.Target
	Username     string `json:"username"`
	Password     string `json:"password"`
	PrivateKey   string `json:"privateKey,omitempty"`
	Passphrase   string `json:"passphrase,omitempty"`
	SudoPassword string `json:"sudoPassword,omitempty"`
	Fingerprint  string `json:"fingerprint"`
	Action       string `json:"action"`
	Confirm      bool   `json:"confirm"`
	ConfirmName  string `json:"confirmName"`
}

func (s *Server) maintenance(w http.ResponseWriter, r *http.Request) {
	if s.demo || r.TLS == nil {
		fail(w, 403, "Bakım için HTTPS yönetici panelini kullanın.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 48<<10)
	var input maintenanceRequest
	if !parse(w, r, &input) {
		return
	}
	if !input.Confirm {
		fail(w, 400, "İşlemi açıkça onaylayın.")
		return
	}
	req := provision.Request{Target: input.Target, Username: input.Username, Password: input.Password, PrivateKey: input.PrivateKey, Passphrase: input.Passphrase, SudoPassword: input.SudoPassword, Fingerprint: input.Fingerprint}
	if input.Action == "kube_on" {
		if !deploy.ValidNamespace(input.Namespace) {
			fail(w, 400, "Tek bir namespace girin. En fazla 63 küçük harf, rakam ve arada tire kullanın.")
			return
		}
	} else if input.Namespace != "" {
		fail(w, 400, "Bu işlem namespace kabul etmiyor.")
		return
	}
	switch input.Action {
	case "retire":
		if req != (provision.Request{}) {
			fail(w, 400, "Merkezden çıkarma işleminde SSH bilgisi göndermeyin.")
			return
		}
	case "update", "repair", "remove", "nvidia_on", "nvidia_off", "docker_on", "docker_off", "rotate", "kube_on", "kube_off":
		if s.publicURL == "" {
			fail(w, 403, "Merkez adresini yapılandırın.")
			return
		}
		if err := req.Validate(); err != nil {
			fail(w, 400, err.Error())
			return
		}
	default:
		fail(w, 400, "Geçersiz ajan işlemi.")
		return
	}
	id := number(r.PathValue("id"))
	job := installation{ID: secret(), Stage: "connecting", AgentID: id, started: time.Now()}
	if !s.reserveInstall(job) {
		fail(w, 409, "Başka bir kurulum veya bakım devam ediyor.")
		return
	}
	started := false
	defer func() {
		if !started {
			s.releaseMaintenance(job.ID)
		}
	}()
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	t, err := loadTarget(tx, id)
	if failed(w, err) {
		return
	}
	if input.ExpectedBuild != "" || input.ExpectedBundle != "" {
		if input.Action != "update" || t.Build == "" || t.Bundle == "" || t.Build == t.Bundle || t.Build != input.ExpectedBuild || t.Bundle != input.ExpectedBundle || t.Fingerprint == "" || t.Fingerprint != input.Fingerprint || t.IP != input.IP || t.Port != input.Port {
			fail(w, 409, "Sürüm veya kayıtlı SSH hedefi değişti. Ajanları yeniden seçin.")
			return
		}
	}
	if t.Removed != 0 {
		fail(w, 409, "Ajan zaten kaldırılmış.")
		return
	}
	if (input.Action == "remove" || input.Action == "retire" || input.Action == "rotate" || input.Action == "docker_on" || input.Action == "kube_on") && input.ConfirmName != t.name {
		fail(w, 400, "Onay için ajan adını aynen yazın.")
		return
	}
	switch input.Action {
	case "kube_on":
		if t.KubeNamespace != "" || t.KubeReported {
			fail(w, 409, "Ajanın mevcut Kubernetes ayarı korunuyor. Yeni erişim açmadan önce mevcut bağlantıyı kontrol edin.")
			return
		}
		if t.Build == "" || t.Build != t.Bundle {
			fail(w, 409, "Önce Ajanı güncelle işlemini tamamlayın.")
			return
		}
		job.kubeNamespace = input.Namespace
	case "kube_off":
		if t.KubeNamespace == "" {
			fail(w, 409, "Bu ajan için panelden açılmış Kubernetes erişimi bulunamadı.")
			return
		}
		job.kubeNamespace = t.KubeNamespace
	case "remove":
		if t.KubeNamespace != "" {
			fail(w, 409, "Ajanı kaldırmadan önce Kubernetes erişimini kapatın.")
			return
		}
	}
	if input.Action == "retire" {
		if t.last > 0 && now()-t.last < offlineAfter {
			fail(w, 409, "Çevrimiçi bir ajan yalnızca merkezden çıkarılamaz.")
			return
		}
	} else {
		if t.IP != "" && !net.ParseIP(t.IP).Equal(net.ParseIP(req.IP)) {
			fail(w, 409, "IP adresi seçilen ajanla eşleşmiyor.")
			return
		}
		if t.Fingerprint != "" && t.Fingerprint != req.Fingerprint {
			fail(w, 409, "SSH sunucu anahtarı kayıtlı makineyle eşleşmiyor. Parola hedefe gönderilmedi.")
			return
		}
		if !s.allowInstallRequest() {
			fail(w, 429, "Çok sayıda istek gönderildi. Bir dakika sonra tekrar deneyin.")
			return
		}
	}
	_, err = tx.Exec(`INSERT INTO agent_jobs(id,agent_id,action,stage,started) VALUES(?,?,?,?,?)`, job.ID, id, input.Action, job.Stage, job.started.UnixMilli())
	if failed(w, err) {
		return
	}
	event := changeEvent(r, id, t.name, "")
	// Action is restricted by the switch and the agent_jobs CHECK above.
	event.Action = "agent." + input.Action
	if input.Action == "rotate" {
		event.Detail = "SSH üzerinden yenileme"
	}
	if job.kubeNamespace != "" {
		event.Detail = "Namespace · " + job.kubeNamespace
	}
	event.Outcome = "running"
	job.auditID, err = event.insert(tx)
	if failed(w, err) {
		return
	}
	if input.Action == "retire" {
		if failed(w, retireAgent(tx, id)) || failed(w, finishJob(tx, job, "ready", "")) || failed(w, tx.Commit()) {
			return
		}
		job.Stage = "ready"
	} else {
		if failed(w, tx.Commit()) {
			return
		}
		started = true
		go s.runMaintenance(job, input.Action, req, t)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
	}
	respond(w, job)
}

func (s *Server) releaseMaintenance(id string) {
	s.mu.Lock()
	delete(s.jobs, id)
	s.mu.Unlock()
}

func finishJob(tx *sql.Tx, job installation, stage, reason string) error {
	_, err := tx.Exec("UPDATE agent_jobs SET stage=?,error=?,finished=? WHERE id=? AND finished=0", stage, reason, now(), job.ID)
	if err != nil {
		return err
	}
	return finishAudit(tx, job, stage)
}

func (s *Server) runMaintenance(job installation, action string, req provision.Request, previous maintenanceTarget) {
	defer s.releaseMaintenance(job.ID)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	finish := func(stage, reason string) {
		tx, err := s.db.Begin()
		if err == nil {
			defer tx.Rollback()
			if err = finishJob(tx, job, stage, reason); err == nil {
				err = tx.Commit()
			}
		}
		if err != nil {
			log.Printf("Ajan bakım sonucu kaydedilemedi: %v", err)
		}
	}
	remote, err := provision.OpenInstalled(ctx, req)
	if err != nil {
		finish("failed", err.Error())
		return
	}
	defer remote.Close()
	sudoPassword := req.PrivilegePassword()
	req.PrivateKey, req.Password, req.Passphrase, req.SudoPassword = "", "", "", ""
	var replacement string
	var keyHash []byte
	if action == "rotate" {
		replacement = secret()
		keyHash = digest(replacement)
		if err = s.prepareKey(job, keyHash); err != nil {
			finish("failed", "Yeni anahtar hazırlanamadı.")
			return
		}
	}
	var bundle *bytes.Reader
	if job.kubeNamespace != "" {
		bundle, err = deploy.KubernetesMaintenance(remote.Arch, action, s.publicURL, previous.tokenHash, job.AgentID, job.kubeNamespace)
	} else {
		bundle, err = deploy.Maintenance(remote.Arch, action, s.publicURL, previous.tokenHash, s.agentCA, replacement)
	}
	replacement = ""
	if err != nil {
		finish("failed", "Linux bakım paketi hazırlanamadı.")
		return
	}
	if _, err = s.db.Exec("UPDATE agent_jobs SET stage='applying' WHERE id=?", job.ID); err != nil {
		finish("failed", "İşlem başlatılamadı.")
		return
	}
	err = remote.Install(sudoPassword, bundle)
	sudoPassword = ""
	remote.Close()
	if errors.Is(err, provision.ErrUncertain) {
		finish("pending", "SSH bağlantısı kesildi. Sonuç doğrulanamadı. Ajan kaydı korundu, hedefi kontrol edin.")
		return
	}
	if err != nil {
		finish("failed", err.Error())
		return
	}
	after := now()
	if err = s.saveMaintenance(job, req, action); err != nil {
		finish("pending", "Hedefte işlem uygulandı ancak merkez güncellenemedi. Ajan kaydını kontrol edin.")
		return
	}
	if action == "remove" {
		return
	}

	// An old inventory, a metrics post or a heartbeat from the previous
	// process cannot confirm that the replacement actually connected.
	ctxWait, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		var ok bool
		if job.kubeNamespace != "" {
			ok, err = s.verifiedKubeAccess(job, action, previous.instance, after)
		} else if action == "update" || action == "repair" {
			ok, err = s.verifiedInventory(job, remote.Arch, deploy.Build(remote.Arch), previous.instance)
		} else {
			ok, err = s.verifiedAccess(job.AgentID, action, after, keyHash)
		}
		if err == nil && ok {
			finish("ready", "")
			return
		}
		select {
		case <-ctxWait.Done():
			finish("pending", "İşlem yeni envanterle doğrulanamadı. Ajan kaydı korundu. Hedefte logscope-agent günlüğünü kontrol edin.")
			return
		case <-tick.C:
		}
	}
}

func (s *Server) verifiedInventory(job installation, arch, build, previous string) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM agent_state a WHERE agent_id=? AND synced>=?
 AND arch=? AND build=? AND build!='' AND instance!='' AND instance!=? AND removed=0
 AND EXISTS(SELECT 1 FROM sources WHERE agent_id=a.agent_id AND present=1 AND kind='service'))`,
		job.AgentID, job.started.UnixMilli(), arch, build, previous).Scan(&ok)
	return ok, err
}

func (s *Server) saveMaintenance(job installation, req provision.Request, action string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = rememberTarget(tx, job.AgentID, req); err != nil {
		return err
	}
	if action == "kube_on" {
		if _, err = tx.Exec("INSERT INTO managed_kube_access(agent_id,namespace) VALUES(?,?)", job.AgentID, job.kubeNamespace); err != nil {
			return err
		}
	} else if action == "kube_off" {
		if _, err = tx.Exec("DELETE FROM managed_kube_access WHERE agent_id=? AND namespace=?", job.AgentID, job.kubeNamespace); err != nil {
			return err
		}
	}
	if err = setJobAccess(tx, job.AgentID, action); err != nil {
		return err
	}
	if action == "remove" {
		if err = retireAgent(tx, job.AgentID); err != nil {
			return err
		}
		err = finishJob(tx, job, "ready", "")
	} else {
		_, err = tx.Exec("UPDATE agent_jobs SET stage='inventory' WHERE id=?", job.ID)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Keep the agent/source IDs, cursors, logs, metrics and log alarms intact.
// Release the original name for a fresh installation with a different key.
func retireAgent(tx *sql.Tx, id int64) error {
	at := now()
	if _, err := tx.Exec(`INSERT INTO agent_state(agent_id,removed) VALUES(?,?)
 ON CONFLICT(agent_id) DO UPDATE SET removed=excluded.removed`, id, at); err != nil {
		return err
	}
	if _, err := tx.Exec("UPDATE maintenance_windows SET stopped=?,stopped_by='Merkez' WHERE agent_id=? AND stopped=0 AND ends>?", at, id, at); err != nil {
		return err
	}
	// A manually enrolled agent could already have the intended archive name.
	if _, err := tx.Exec(`UPDATE agents AS a SET token_hash=?,issue='',
 name=name||' [#'||id||']'||CASE WHEN EXISTS(
   SELECT 1 FROM agents b WHERE b.name=a.name||' [#'||a.id||']'
 ) THEN ' '||hex(randomblob(8)) ELSE '' END WHERE id=?`, digest(secret()), id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE sources SET tracked=0,present=0,issue='' WHERE agent_id=?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE source_health SET down_since=0 WHERE source_id IN (SELECT id FROM sources WHERE agent_id=?)`, id); err != nil {
		return err
	}
	if _, err := tx.Exec("DELETE FROM kube_health WHERE source_id IN (SELECT id FROM sources WHERE agent_id=?)", id); err != nil {
		return err
	}
	const health = `category!='log' AND resolved IS NULL AND
 (agent_id=? OR source_id IN (SELECT id FROM sources WHERE agent_id=?))`
	if _, err := tx.Exec(`UPDATE deliveries SET state='cancelled',finished=? WHERE state='pending' AND alarm_id IN (SELECT id FROM alarms WHERE `+health+")", at, id, id); err != nil {
		return err
	}
	_, err := tx.Exec(`UPDATE alarms SET resolved=?,resolution='monitoring_stopped' WHERE `+health, at, id, id)
	return err
}

// A fresh host inventory alone is not evidence that the reader has access.
// Accept an empty namespace, but never a denied, wider or stale inventory.
func (s *Server) verifiedKubeAccess(job installation, action, previous string, after int64) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM agent_state st
 LEFT JOIN kube_clusters k ON k.agent_id=st.agent_id
 WHERE st.agent_id=? AND st.removed=0 AND st.synced>=? AND st.instance!='' AND st.instance!=?
 AND EXISTS(SELECT 1 FROM sources WHERE agent_id=st.agent_id AND present=1 AND kind='service')
 AND CASE ?
 WHEN 'kube_on' THEN json_extract(k.inventory,'$.name')='kube-'||st.agent_id
    AND coalesce(json_extract(k.inventory,'$.issue'),'')=''
    AND coalesce(json_extract(k.inventory,'$.nodeInventory'),0)=0
    AND json_array_length(k.inventory,'$.namespaces')=1
    AND json_extract(k.inventory,'$.namespaces[0]')=?
 WHEN 'kube_off' THEN k.agent_id IS NULL AND NOT EXISTS(SELECT 1 FROM sources WHERE agent_id=st.agent_id AND present=1 AND kind='kubernetes')
 ELSE 0 END)`, job.AgentID, after, previous, action, job.kubeNamespace).Scan(&ok)
	return ok, err
}

// Keep the version picker independent of individual SSH job histories.
func (s *Server) agentReleases(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT a.id,a.name,coalesce(s.ssh_ip,''),coalesce(s.ssh_port,22),
 coalesce(s.fingerprint,''),coalesce(s.arch,''),coalesce(s.build,'')
 FROM agents a LEFT JOIN agent_state s ON s.agent_id=a.id WHERE coalesce(s.removed,0)=0 ORDER BY a.id`)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	out := []object{}
	for rows.Next() {
		var id int64
		var port int
		var name, ip, pin, arch, build string
		if failed(w, rows.Scan(&id, &name, &ip, &port, &pin, &arch, &build)) {
			return
		}
		out = append(out, object{"id": id, "name": name, "ip": ip, "port": port, "fingerprint": pin, "arch": arch, "build": build, "bundle": deploy.Build(arch)})
	}
	if !failed(w, rows.Err()) {
		respond(w, object{"agents": out})
	}
}
