package api

import (
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

var errFactorKey = errors.New("doğrulama anahtarı okunamadı")

type enrollment struct {
	session, secret string
	expires         time.Time
}

func otpStep(secret, code string, at time.Time) (int64, bool) {
	if len(code) != 6 {
		return 0, false
	}
	for _, offset := range []int64{0, -1, 1} {
		step := at.Unix()/30 + offset
		ok, err := totp.ValidateCustom(code, secret, time.Unix(step*30, 0), totp.ValidateOpts{Period: 30, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
		if err == nil && ok {
			return step, true
		}
	}
	return 0, false
}
func mfaKey(id int64) string { return fmt.Sprintf("totp:%d", id) }

// accessMu serializes changes to credentials. Never issue a session until
// the accepted time step or single-use recovery has been committed.
func (s *Server) verifyFactor(r *http.Request, u identity, code string) (bool, error) {
	var sealed, recovery []byte
	var last int64
	err := s.db.QueryRow("SELECT secret,recovery,last_step FROM panel_mfa WHERE user_id=?", u.ID).Scan(&sealed, &recovery, &last)
	if err == sql.ErrNoRows {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if subtle.ConstantTimeCompare(recovery, digest(code)) == 1 {
		tx, err := s.db.BeginTx(r.Context(), nil)
		if err != nil {
			return false, err
		}
		defer tx.Rollback()
		if _, err = tx.Exec("DELETE FROM panel_mfa WHERE user_id=?", u.ID); err != nil {
			return false, err
		}
		e := auditFor(r, u, "session.mfa")
		e.Detail = "Kurtarma koduyla iki adımlı doğrulama kapatıldı"
		if _, err = e.insert(tx); err != nil {
			return false, err
		}
		if err = tx.Commit(); err != nil {
			return false, err
		}
		s.revoke(map[int64]bool{u.ID: true})
		return true, nil
	}
	seed, err := s.vault.OpenSecret(mfaKey(u.ID), sealed)
	if err != nil {
		return false, errFactorKey
	}
	step, ok := otpStep(seed, code, time.Now())
	if !ok || step <= last {
		return false, nil
	}
	res, err := s.db.Exec("UPDATE panel_mfa SET last_step=? WHERE user_id=? AND last_step<?", step, u.ID, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Server) mfa(w http.ResponseWriter, r *http.Request) {
	u := actor(r.Context())
	var req struct {
		Current string `json:"current"`
		Code    string `json:"code"`
		Enabled bool   `json:"enabled"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	if r.Method != "GET" && !parse(w, r, &req) {
		return
	}
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if !s.authorized(r) {
		fail(w, 401, "Yeniden oturum açın.")
		return
	}
	var enabled bool
	if failed(w, s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM panel_mfa WHERE user_id=?)", u.ID).Scan(&enabled)) {
		return
	}
	if r.Method == "GET" {
		respond(w, object{"enabled": enabled})
		return
	}
	if s.notificationsLocked {
		fail(w, 503, "Merkez anahtarını kontrol edin.")
		return
	}
	success, ok := s.allowAttempt(w, r, u.Username)
	if !ok {
		return
	}
	verified := false
	if u.ID == 0 {
		verified = subtle.ConstantTimeCompare(s.password[:], digest(req.Current)) == 1
	} else {
		var hash []byte
		if failed(w, s.db.QueryRow("SELECT password_hash FROM panel_users WHERE id=? AND enabled=1", u.ID).Scan(&hash)) {
			return
		}
		verified = verifyPassword(req.Current, hash)
	}
	if !verified {
		fail(w, 400, "Mevcut parola hatalı.")
		return
	}
	c, _ := r.Cookie("logscope")
	at := time.Now()
	for id, pending := range s.enrollments {
		if !pending.expires.After(at) {
			delete(s.enrollments, id)
		}
	}
	if r.Method == "POST" {
		if enabled {
			fail(w, 409, "İki adımlı doğrulama zaten açık.")
			return
		}
		k, err := totp.Generate(totp.GenerateOpts{Issuer: "Logscope", AccountName: u.Username, SecretSize: 20})
		if failed(w, err) {
			return
		}
		s.enrollments[u.ID] = enrollment{session: c.Value, secret: k.Secret(), expires: at.Add(5 * time.Minute)}
		success()
		respond(w, object{"secret": k.Secret()})
		return
	}
	if enabled == req.Enabled {
		fail(w, 409, "Doğrulama ayarı değişti. Sayfayı yenileyin.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	recovery := ""
	detail := "İki adımlı doğrulama kapatıldı"
	if req.Enabled {
		setup := s.enrollments[u.ID]
		if setup.session != c.Value || !setup.expires.After(at) {
			fail(w, 409, "Kurulum süresi doldu. Yeniden başlatın.")
			return
		}
		step, ok := otpStep(setup.secret, strings.TrimSpace(req.Code), at)
		if !ok {
			fail(w, 400, "Doğrulama kodu geçersiz.")
			return
		}
		sealed, err := s.vault.SealSecret(mfaKey(u.ID), setup.secret)
		if failed(w, err) {
			return
		}
		recovery = secret()
		if _, err = tx.Exec("INSERT INTO panel_mfa(user_id,secret,recovery,last_step) VALUES(?,?,?,?)", u.ID, sealed, digest(recovery), step); failed(w, err) {
			return
		}
		detail = "İki adımlı doğrulama açıldı"
	} else {
		var sealed []byte
		var last int64
		if failed(w, tx.QueryRow("SELECT secret,last_step FROM panel_mfa WHERE user_id=?", u.ID).Scan(&sealed, &last)) {
			return
		}
		seed, err := s.vault.OpenSecret(mfaKey(u.ID), sealed)
		if failed(w, err) {
			return
		}
		if step, ok := otpStep(seed, strings.TrimSpace(req.Code), at); !ok || step <= last {
			fail(w, 400, "Yeni bir doğrulama kodu girin.")
			return
		}
		if _, err = tx.Exec("DELETE FROM panel_mfa WHERE user_id=?", u.ID); failed(w, err) {
			return
		}
	}
	if failed(w, s.commitChange(tx, r, u.ID, u.Username, detail)) {
		return
	}
	success()
	delete(s.enrollments, u.ID)
	delete(s.knownSignIns, u.Username)
	s.mu.Lock()
	for k, v := range s.sessions {
		if v.ID == u.ID && k != c.Value {
			delete(s.sessions, k)
			delete(s.previews, k)
		}
	}
	s.mu.Unlock()
	s.wakeStreams()
	respond(w, object{"enabled": req.Enabled, "recovery": recovery})
}
