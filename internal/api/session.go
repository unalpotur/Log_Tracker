package api

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

type identity struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
	revision int64
}

type panelSession struct {
	identity
	expires time.Time
}

var owner = identity{Username: "admin", Role: "admin"}

type identityKey struct{}

func actor(ctx context.Context) identity {
	return ctx.Value(identityKey{}).(identity)
}

func (s *Server) session(r *http.Request) (identity, bool) {
	if s.demo {
		return owner, true
	}
	c, err := r.Cookie("logscope")
	if err != nil {
		return identity{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.sessions[c.Value]
	return v.identity, ok && time.Now().Before(v.expires)
}

func (s *Server) authorized(r *http.Request) bool {
	_, ok := s.session(r)
	return ok
}

// Matches registered patterns (including HEAD on a GET route), never a raw
// request path. New panel endpoints are administrator-only by default.
func (u identity) allows(pattern string) bool {
	if u.Role == "admin" {
		return true
	}
	switch pattern {
	case "GET /api/v1/session/mfa", "POST /api/v1/session/mfa/setup", "PUT /api/v1/session/mfa", "GET /api/v1/session", "PUT /api/v1/session/password",
		"GET /api/v1/overview", "GET /api/v1/logs", "GET /api/v1/logs/stream", "GET /api/v1/alarms",
		"GET /api/v1/agents/{id}/sources", "GET /api/v1/agents/{id}/metrics", "GET /api/v1/sources/{id}/replacements":
		return u.Role == "operator" || u.Role == "viewer"
	case "PATCH /api/v1/sources/{id}", "POST /api/v1/rules/preview",
		"POST /api/v1/logs/{id}/analyze", "POST /api/v1/alarms/{id}/analyze", "POST /api/v1/alarms/{id}/resolve", "POST /api/v1/alarms/resolve":
		return u.Role == "operator"
	}
	return false
}

func (s *Server) panelHandler(pattern string, fn http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, ok := s.session(r)
		if !ok {
			fail(w, 401, "Oturum açmanız gerekiyor.")
			return
		}
		action := auditActions[pattern]
		allowed := u.allows(pattern)
		if !s.demo && (action != "" || !allowed) {
			response := &auditResponse{ResponseWriter: w}
			defer s.auditFailure(response, r, u, action)
			w = response
		}
		if !allowed {
			fail(w, 403, "Bu işlem için yetkiniz yok.")
			return
		}
		fn(w, r.WithContext(context.WithValue(r.Context(), identityKey{}, u)))
	}
}

// Column names are fixed SQL expressions at the call sites. Only decimal
// integers from the authenticated session are interpolated. The revision
// guards transactions queued before a user's access was changed.
func agentScope(ctx context.Context, column string) string {
	u := actor(ctx)
	if u.Role == "admin" {
		return ""
	}
	return " AND " + column + ` IN (SELECT ca.agent_id FROM customer_agents ca
 JOIN user_groups ug ON ug.group_id=ca.group_id JOIN panel_users pu ON pu.id=ug.user_id
 WHERE pu.enabled=1 AND pu.id=` + strconv.FormatInt(u.ID, 10) + " AND pu.revision=" + strconv.FormatInt(u.revision, 10) + ")"
}

func logScope(ctx context.Context) string {
	scope := agentScope(ctx, "agent_id")
	if scope == "" {
		return ""
	}
	return " AND source_id IN (SELECT id FROM sources WHERE 1=1" + scope + ")"
}

func (s *Server) sessionInfo(w http.ResponseWriter, r *http.Request) {
	respond(w, actor(r.Context()))
}

// Format 1 stores a random salt and an Argon2id digest. Keep the cost fixed
// instead of accepting parameters from requests or untrusted database fields.
func passwordKey(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func newPasswordHash(password string) []byte {
	hash := make([]byte, 17, 49)
	hash[0] = 1
	rand.Read(hash[1:])
	return append(hash, passwordKey(password, hash[1:])...)
}

func verifyPassword(password string, hash []byte) bool {
	valid := len(hash) == 49 && hash[0] == 1
	if !valid {
		hash = make([]byte, 49)
	}
	return subtle.ConstantTimeCompare(passwordKey(password, hash[1:17]), hash[17:]) == 1 && valid
}

func passwordLongEnough(password string) bool {
	return utf8.RuneCountInString(password) >= 4
}

func validPassword(password string) bool {
	return len(password) <= 1024 && passwordLongEnough(strings.TrimSpace(password))
}

const passwordHint = "Parola en az 4 karakter, en fazla 1024 bayt olmalı."

// Called with accessMu held. Reserve the attempt before the expensive hash.
// A successful sign-in cannot clear failures against other accounts.
func (s *Server) allowAttempt(w http.ResponseWriter, r *http.Request, username string) (func(), bool) {
	ip := loginIP(r)
	t := time.Now()
	for host, times := range s.loginAttempts {
		for len(times) > 0 && t.Sub(times[0]) > time.Minute {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(s.loginAttempts, host)
		} else {
			s.loginAttempts[host] = times
		}
	}
	attempts := s.loginAttempts[ip]
	if len(attempts) >= 8 {
		w.Header().Set("Retry-After", strconv.Itoa(max(1, 61-int(t.Sub(attempts[0])/time.Second))))
		fail(w, 429, "Bir dakika sonra tekrar deneyin.")
		return nil, false
	}
	accountSuccess, ok := s.reserveAccount(w, username, ip, t)
	if !ok {
		return nil, false
	}
	s.loginAttempts[ip] = append(attempts, t)
	return func() { s.loginAttempts[ip] = attempts; accountSuccess() }, true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !parse(w, r, &req) {
		return
	}
	// Serialize password work with account changes, never with log ingestion.
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if r.Context().Err() != nil {
		return
	}
	ip := loginIP(r)
	reject, ok := s.signInWindow(w, req.Username, ip, time.Now())
	if !ok {
		return
	}
	success, ok := s.allowAttempt(w, r, req.Username)
	if !ok {
		return
	}
	username := strings.TrimSpace(req.Username)
	var u identity
	var valid bool
	if username == "" || strings.EqualFold(username, owner.Username) {
		u = owner
		valid = subtle.ConstantTimeCompare(s.password[:], digest(req.Password)) == 1
	} else {
		var hash []byte
		var enabled bool
		err := s.db.QueryRowContext(r.Context(), `SELECT id,username,role,revision,password_hash,enabled FROM panel_users WHERE username=?`, username).Scan(&u.ID, &u.Username, &u.Role, &u.revision, &hash, &enabled)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			failed(w, err)
			return
		}
		valid = verifyPassword(req.Password, hash) && enabled
	}
	reason := "Kullanıcı adı veya parola hatalı."
	if valid {
		var err error
		valid, err = s.verifyFactor(r, u, strings.TrimSpace(req.Code))
		switch {
		case errors.Is(err, errFactorKey):
			reason = "Doğrulama anahtarı okunamadı. Tek kullanımlık kurtarma kodunuzu girin veya merkez yöneticisine başvurun."
		case err != nil:
			failed(w, err)
			return
		default:
			reason = "Yeni bir doğrulama kodu veya kurtarma kodu girin."
		}
	}
	if !valid {
		reject()
		e := auditFor(r, identity{}, "session.login")
		e.Outcome, e.Status = "rejected", 401
		s.recordAudit(e)
		fail(w, 401, reason)
		return
	}
	success()
	s.recordAudit(auditFor(r, u, "session.login"))
	t := time.Now()
	s.rememberSignIn(u, ip, t)
	key := secret()
	old, _ := r.Cookie("logscope")
	s.mu.Lock()
	for k, session := range s.sessions {
		if !t.Before(session.expires) || (old != nil && k == old.Value) {
			delete(s.sessions, k)
			delete(s.previews, k)
		}
	}
	s.sessions[key] = panelSession{u, t.Add(8 * time.Hour)}
	s.mu.Unlock()
	if old != nil {
		s.wakeStreams()
	}
	http.SetCookie(w, &http.Cookie{Name: "logscope", Value: key, Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode, MaxAge: 28800})
	respond(w, object{"ok": true, "user": u})
}

func (s *Server) revoke(ids map[int64]bool) {
	if len(ids) == 0 {
		return
	}
	for name, addresses := range s.knownSignIns {
		if len(addresses) > 0 && ids[addresses[0].userID] {
			delete(s.knownSignIns, name)
		}
	}
	s.mu.Lock()
	for key, session := range s.sessions {
		if ids[session.ID] {
			delete(s.sessions, key)
			delete(s.previews, key)
		}
	}
	s.mu.Unlock()
	s.wakeStreams()
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	u := actor(r.Context())
	if u.ID == 0 {
		fail(w, 403, "Kurulum yöneticisinin parolası merkezde değiştirilir.")
		return
	}
	var req struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if !parse(w, r, &req) {
		return
	}
	if !validPassword(req.Password) || req.Current == req.Password {
		fail(w, 400, "Farklı bir parola seçin. "+passwordHint)
		return
	}
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	if !s.authorized(r) {
		fail(w, 401, "Yeniden oturum açın.")
		return
	}
	success, ok := s.allowAttempt(w, r, u.Username)
	if !ok {
		return
	}
	var hash []byte
	if failed(w, s.db.QueryRowContext(r.Context(), "SELECT password_hash FROM panel_users WHERE id=?", u.ID).Scan(&hash)) {
		return
	}
	if !verifyPassword(req.Current, hash) {
		fail(w, 400, "Mevcut parola hatalı.")
		return
	}
	success()
	next := newPasswordHash(req.Password)
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	_, err = tx.Exec("UPDATE panel_users SET password_hash=?,revision=revision+1 WHERE id=?", next, u.ID)
	if failed(w, err) {
		return
	}
	_, err = tx.Exec("UPDATE access_state SET version=version+1")
	if failed(w, err) || failed(w, s.commitChange(tx, r, u.ID, u.Username, "")) {
		return
	}
	s.revoke(map[int64]bool{u.ID: true})
	s.logout(w, r)
}

func visibleAgent(w http.ResponseWriter, r *http.Request, tx *sql.Tx, id int64) bool {
	var exists int
	return !failed(w, tx.QueryRow("SELECT 1 FROM agents WHERE id=?"+agentScope(r.Context(), "id"), id).Scan(&exists))
}
