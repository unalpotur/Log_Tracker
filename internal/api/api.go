package api

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"logscope/internal/analysis"
	"logscope/internal/notify"
	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schema string

type Server struct {
	proxies             []netip.Prefix
	accountAttempts     map[loginOrigin]loginLimit
	unfamiliarFailures  map[string][]time.Time
	knownSignIns        map[string][]confirmedAddress
	enrollments         map[int64]enrollment
	readers             *sql.DB
	db                  *sql.DB
	analyzer            *analysis.Analyzer
	password            [32]byte
	demo                bool
	mu                  sync.Mutex
	logUpdates          chan struct{}
	purgeWake           chan struct{}
	sessions            map[string]panelSession
	accessMu            sync.Mutex
	previews            map[string]cleanupPreview
	loginAttempts       map[string][]time.Time
	publicURL           string
	agentCA             []byte
	jobs                map[string]installation
	installRequests     []time.Time
	vault               notify.Vault
	sender              sender
	notificationsLocked bool
}

// A canceled query may force database/sql to replace the physical connection.
// SQLite connection settings must be applied on every open, including retries.
func sqliteDSN(path string) string {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	return path + sep + "_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)"
}

func Open(path, password string, demo bool) (*Server, error) {
	if demo {
		path = ":memory:"
	} else if !passwordLongEnough(password) {
		return nil, errors.New("LOGSCOPE_PASSWORD en az 4 karakter olmalı")
	}
	proxies, err := proxyNetworks(os.Getenv("LOGSCOPE_TRUSTED_PROXIES"))
	if err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", sqliteDSN(path))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err = initializeSchema(db); err == nil {
		err = adoptDiskIncidents(db)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	if _, err = db.Exec(`UPDATE agent_jobs SET stage='interrupted',finished=?,error='Merkez yeniden başladı. İşlem sonucu doğrulanamadı. Hedefteki servisi kontrol edin.' WHERE finished=0`, now()); err != nil {
		db.Close()
		return nil, err
	}
	if _, err = db.Exec(`UPDATE audit_events SET outcome='interrupted',finished=? WHERE outcome='running' AND id NOT IN (SELECT audit_id FROM archive_purges)`, now()); err != nil {
		db.Close()
		return nil, err
	}
	s := &Server{db: db, proxies: proxies, accountAttempts: map[loginOrigin]loginLimit{}, enrollments: map[int64]enrollment{}, password: sha256.Sum256([]byte(password)), demo: demo, sessions: map[string]panelSession{}, loginAttempts: map[string][]time.Time{}}
	s.unfamiliarFailures = make(map[string][]time.Time)
	s.knownSignIns = make(map[string][]confirmedAddress)
	s.analyzer = analysis.New(os.Getenv("LOGSCOPE_AI_SOCKET"), demo)
	s.logUpdates = make(chan struct{})
	s.purgeWake = make(chan struct{}, 1)
	s.previews = make(map[string]cleanupPreview)
	if !demo {
		if err = s.initNotifications(path); err != nil {
			// A missing key must not prevent agents from uploading their logs.
			s.notificationsLocked = true
			log.Print("Bildirim gönderimi duraklatıldı. Veritabanının .notifications.key dosyasını ve izinlerini kontrol edin.")
		}
	}
	if demo {
		if err = s.seed(); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err = s.openReaders(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// A private in-memory database can only be read from its original connection.
// Disk-backed installations use WAL snapshots without occupying the writer.
func (s *Server) openReaders() error {
	var file string
	if err := s.db.QueryRow("SELECT file FROM pragma_database_list WHERE name='main'").Scan(&file); err != nil {
		return err
	}
	s.readers = s.db
	if file == "" {
		return nil
	}
	uri := url.URL{Scheme: "file", Path: file, RawQuery: "mode=ro&_pragma=query_only(1)"}
	pool, err := sql.Open("sqlite", sqliteDSN(uri.String()))
	if err != nil {
		return err
	}
	pool.SetMaxOpenConns(4)
	pool.SetMaxIdleConns(4)
	if err = pool.Ping(); err != nil {
		pool.Close()
		return err
	}
	s.readers = pool
	return nil
}
func (s *Server) Close() error {
	if s.readers != nil && s.readers != s.db {
		return errors.Join(s.readers.Close(), s.db.Close())
	}
	return s.db.Close()
}
func secret() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
func digest(v string) []byte { h := sha256.Sum256([]byte(v)); return h[:] }
func now() int64             { return time.Now().UnixMilli() }

type object = map[string]any

func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, status int, reason string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(object{"error": reason})
}

// Cancellation can also surface as a driver-specific error from Rows.Scan.
// Check the request itself without suppressing real database failures.
type requestResponse struct {
	http.ResponseWriter
	ctx context.Context
}

func (w *requestResponse) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func disconnected(w http.ResponseWriter) bool {
	for {
		if req, ok := w.(*requestResponse); ok {
			return req.ctx.Err() != nil
		}
		wrapped, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return false
		}
		w = wrapped.Unwrap()
	}
}
func failed(w http.ResponseWriter, err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || disconnected(w) {
		return true
	}
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 404, "Kayıt bulunamadı.")
	} else {
		log.Printf("Veritabanı hatası: %v", err)
		fail(w, 500, "Veritabanı işlemi tamamlanamadı.")
	}
	return true
}
func parse(w http.ResponseWriter, r *http.Request, out any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		fail(w, 415, "JSON gerekli.")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20))
	dec.DisallowUnknownFields()
	if dec.Decode(out) != nil || dec.Decode(&struct{}{}) != io.EOF {
		fail(w, 400, "Geçersiz veya çok büyük JSON gövdesi.")
		return false
	}
	return true
}
func number(v string) int64 { i, _ := strconv.ParseInt(v, 10, 64); return i }
func (s *Server) Handler(ui fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if !failed(w, s.db.PingContext(r.Context())) {
			respond(w, object{"ok": true})
		}
	})
	// A shared demo must never accept real credentials, inventories or logs.
	if !s.demo {
		mux.HandleFunc("POST /api/v1/login", s.login)
		mux.HandleFunc("POST /api/v1/logout", s.logout)
		for pattern, fn := range map[string]http.HandlerFunc{
			"PUT /api/v1/protection/history":            s.saveHistory,
			"POST /api/v1/protection/purge":             s.purge,
			"GET /api/v1/session":                       s.sessionInfo,
			"GET /api/v1/session/mfa":                   s.mfa,
			"POST /api/v1/session/mfa/setup":            s.mfa,
			"PUT /api/v1/session/mfa":                   s.mfa,
			"PUT /api/v1/session/password":              s.changePassword,
			"GET /api/v1/access":                        s.accessList,
			"GET /api/v1/audit":                         s.auditList,
			"GET /api/v1/notification-routing/targets":  s.routingTargets,
			"POST /api/v1/notifications/targets":        s.createDestination,
			"PUT /api/v1/notifications/{kind}/routing":  s.saveRouting,
			"POST /api/v1/notification-routing/preview": s.previewRouting,
			"GET /api/v1/maintenance-windows":           s.listWindows,
			"POST /api/v1/maintenance-windows":          s.createWindow,
			"DELETE /api/v1/maintenance-windows/{id}":   s.stopWindow,
			"POST /api/v1/access/users":                 s.saveUser,
			"PUT /api/v1/access/users/{id}":             s.saveUser,
			"DELETE /api/v1/access/users/{id}":          s.removeAccess,
			"POST /api/v1/access/groups":                s.saveGroup,
			"PUT /api/v1/access/groups/{id}":            s.saveGroup,
			"DELETE /api/v1/access/groups/{id}":         s.removeAccess,
		} {
			mux.HandleFunc(pattern, s.panelHandler(pattern, fn))
		}
		mux.HandleFunc("POST /api/v1/agent/sync", s.syncAgent)
		mux.HandleFunc("POST /api/v1/agent/batch", s.ingest)
		mux.HandleFunc("POST /api/v1/agent/metrics", s.ingestMetrics)
	}
	for pattern, fn := range map[string]http.HandlerFunc{
		"GET /api/v1/notifications":              s.notifications,
		"PUT /api/v1/notifications/{kind}":       s.notifications,
		"DELETE /api/v1/notifications/{kind}":    s.notifications,
		"POST /api/v1/notifications/{kind}/test": s.notifications,
		"POST /api/v1/installs/host-key":         s.hostKey,
		"POST /api/v1/installs":                  s.install,
		"GET /api/v1/installs/{id}":              s.installationStatus,
		"GET /api/v1/overview":                   s.overview,
		"POST /api/v1/agents":                    s.createAgent,
		"POST /api/v1/agents/{id}/rotate":        s.rotate,
		"GET /api/v1/agents/{id}/sources":        s.sources,
		"PUT /api/v1/agents/{id}/disk":           s.diskSettings,
		"GET /api/v1/agents/{id}/metrics":        s.metrics,
		"GET /api/v1/agent-releases":             s.agentReleases,
		"GET /api/v1/agents/{id}/maintenance":    s.maintenanceInfo,
		"POST /api/v1/agents/{id}/maintenance":   s.maintenance,
		"PATCH /api/v1/sources/{id}":             s.changeWatch,
		"GET /api/v1/sources/{id}/replacements":  s.replacements,
		"POST /api/v1/rules/preview":             s.previewRule,
		"GET /api/v1/protection":                 s.protection,
		"POST /api/v1/protection/mask-preview":   s.previewMask,
		"PUT /api/v1/protection/masking":         s.saveMask,
		"POST /api/v1/protection/preview":        s.previewCleanup,
		"PUT /api/v1/protection/retention":       s.retention,
		"POST /api/v1/protection/cleanup":        s.retention,
		"GET /api/v1/logs":                       s.logs,
		"GET /api/v1/logs/stream":                s.streamLogs,
		"GET /api/v1/alarms":                     s.alarms,
		"GET /api/v1/analysis/settings":          s.analysisSettings,
		"PUT /api/v1/analysis/settings":          s.analysisSettings,
		"POST /api/v1/analysis/test":             s.testAnalysis,
		"POST /api/v1/logs/{id}/analyze":         s.analyzeLog,
		"POST /api/v1/alarms/{id}/analyze":       s.analyzeAlarm,
		"POST /api/v1/alarms/resolve":            s.resolveMany,
		"POST /api/v1/alarms/{id}/resolve":       s.resolve,
	} {
		mux.HandleFunc(pattern, s.panelHandler(pattern, fn))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, 404, "Bilinmeyen API adresi.") })
	if ui != nil {
		mux.Handle("/", staticHandler(ui))
	}
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; object-src 'none'; base-uri 'none'")
		w.Header().Set("Cache-Control", "no-store")
		if r.TLS == nil && !s.demo {
			host, _, err := net.SplitHostPort(r.Host)
			if err != nil {
				host = r.Host
			}
			if host != "localhost" && !net.ParseIP(host).IsLoopback() {
				fail(w, 403, "Uzak erişim için HTTPS gerekli.")
				return
			}
		}
		if r.TLS != nil && !s.demo {
			h := r.Host
			if host, _, err := net.SplitHostPort(h); err == nil {
				h = host
			}
			h = strings.Trim(h, "[].")
			if net.ParseIP(h) == nil && strings.Contains(h, ".") {
				w.Header().Set("Strict-Transport-Security", "max-age=31536000")
			}
		}
		protected.ServeHTTP(&requestResponse{w, r.Context()}, s.forwarded(r))
	})
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie("logscope"); e == nil {
		s.mu.Lock()
		session, active := s.sessions[c.Value]
		delete(s.sessions, c.Value)
		delete(s.previews, c.Value)
		s.mu.Unlock()
		s.wakeStreams()
		if active && time.Now().Before(session.expires) {
			s.recordAudit(auditFor(r, session.identity, "session.logout"))
		}
	}
	http.SetCookie(w, &http.Cookie{Name: "logscope", Path: "/", MaxAge: -1, HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode})
	respond(w, object{"ok": true})
}
func (s *Server) agentID(w http.ResponseWriter, r *http.Request) int64 {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var id int64
	if ok && len(token) == 43 {
		h := digest(token)
		if s.db.QueryRowContext(r.Context(), "SELECT id FROM agents WHERE token_hash=?", h).Scan(&id) == nil {
			return id
		}
		if r.Pattern == "POST /api/v1/agent/sync" && s.db.QueryRowContext(r.Context(), eligibleKey, h, now()).Scan(&id) == nil {
			return id
		}
	}
	fail(w, 401, "Ajan anahtarı geçersiz.")
	return 0
}
