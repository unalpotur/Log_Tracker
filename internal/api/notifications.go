package api

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync"
	"time"

	"logscope/internal/notify"
)

type sender interface {
	Send(context.Context, string, notify.Config, notify.Event) error
}

var channelNames = map[string]string{"email": "E-posta", "telegram": "Telegram", "webhook": "Webhook"}

func (s *Server) initNotifications(path string) error {
	var configured bool
	if err := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM notification_channels) OR EXISTS(SELECT 1 FROM panel_mfa)").Scan(&configured); err != nil {
		return err
	}
	vault, err := notify.OpenVault(path, configured)
	if err != nil {
		return err
	}
	s.vault = vault
	if configured {
		rows, err := s.db.Query("SELECT kind, config FROM notification_channels")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var kind string
			var encrypted []byte
			if err := rows.Scan(&kind, &encrypted); err != nil {
				return err
			}
			if _, err := vault.Read(kind, encrypted); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	s.sender = notify.NewSender(os.Getenv("LOGSCOPE_NOTIFY_PRIVATE_HOSTS"))
	return nil
}

func (s *Server) notifications(w http.ResponseWriter, r *http.Request) {
	if s.demo {
		fail(w, 403, "Gerçek bildirimler demo modunda kapalıdır.")
		return
	}
	if s.notificationsLocked {
		fail(w, 503, "Kanal ayarları okunamadı. Veritabanının .notifications.key dosyasını ve erişim izinlerini kontrol edip merkezi yeniden başlatın.")
		return
	}
	if r.Method == "GET" {
		s.notificationOverview(w, r)
		return
	}
	kind := r.PathValue("kind")
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	var change notify.Config
	if r.Method == "PUT" && !parse(w, r, &change) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	dest, err := findDestination(tx, kind)
	if failed(w, err) {
		return
	}
	target := dest.title()
	var encrypted []byte
	var revision int64
	err = tx.QueryRow("SELECT config,revision FROM notification_channels WHERE kind=?", kind).Scan(&encrypted, &revision)
	if err != nil && !(err == sql.ErrNoRows && r.Method == "PUT") {
		failed(w, err)
		return
	}
	t := now()
	if r.Method == "POST" {
		var recent bool
		if failed(w, tx.QueryRow("SELECT EXISTS(SELECT 1 FROM deliveries WHERE channel=? AND event='test' AND created>?)", kind, t-30000).Scan(&recent)) {
			return
		}
		if recent {
			fail(w, 429, "İki deneme arasında 30 saniye bekleyin.")
			return
		}
		var id int64
		err = tx.QueryRow(`INSERT INTO deliveries(channel,revision,event,occurrences,created,next_at)
   VALUES(?,?,'test',0,?,?) RETURNING id`, kind, revision, t, t).Scan(&id)
		if failed(w, err) || failed(w, s.commitChange(tx, r, id, target, "Deneme sıraya alındı")) {
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusAccepted)
		respond(w, object{"id": id})
		return
	}
	detail := ""
	if r.Method == "DELETE" {
		_, err = tx.Exec("DELETE FROM notification_channels WHERE kind=?", kind)
		if err == nil && dest.Name != "" {
			if _, err = tx.Exec("DELETE FROM notification_routes WHERE kind=?", kind); failed(w, err) {
				return
			}
			if _, err = tx.Exec("DELETE FROM notification_routing WHERE kind=?", kind); failed(w, err) {
				return
			}
			_, err = tx.Exec("UPDATE notification_targets SET removed=1 WHERE id=?", kind)
		}
	} else {
		var old notify.Config
		if len(encrypted) > 0 {
			old, err = s.vault.Read(kind, encrypted)
			if failed(w, err) {
				return
			}
		}
		var next notify.Config
		next, err = change.Merge(dest.Kind, old)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		if old == next {
			respond(w, object{"ok": true})
			return
		}
		detail = "Kanal " + onOff(next.Enabled)
		var sealed []byte
		sealed, err = s.vault.Seal(kind, next)
		if failed(w, err) {
			return
		}
		// Replacing or recreating a destination cannot redirect previous alarms.
		if revision == 0 {
			if failed(w, tx.QueryRow("SELECT COALESCE(MAX(revision),0) FROM deliveries WHERE channel=?", kind).Scan(&revision)) {
				return
			}
		}
		_, err = tx.Exec(`INSERT INTO notification_channels(kind,enabled,revision,config) VALUES (?,?,?,?)
  ON CONFLICT(kind) DO UPDATE SET enabled=excluded.enabled,revision=excluded.revision,config=excluded.config`, kind, next.Enabled, revision+1, sealed)
	}
	if failed(w, err) {
		return
	}
	// A stale routing editor must not broaden access for a new destination.
	if _, err = tx.Exec("UPDATE notification_routing SET version=version+1 WHERE kind=?", kind); failed(w, err) {
		return
	}
	_, err = tx.Exec("UPDATE deliveries SET state='cancelled',finished=? WHERE channel=? AND state='pending'", t, kind)
	if failed(w, err) || failed(w, s.commitChange(tx, r, 0, target, detail)) {
		return
	}
	respond(w, object{"ok": true})
}

func (s *Server) notificationOverview(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	result := []object{}
	targets, err := destinations(tx)
	if failed(w, err) {
		return
	}
	for _, dest := range targets {
		kind := dest.ID
		policy, err := loadRouting(tx, kind)
		if failed(w, err) {
			return
		}
		var raw []byte
		err = tx.QueryRow("SELECT config FROM notification_channels WHERE kind=?", kind).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			result = append(result, object{"id": kind, "name": dest.Name, "kind": dest.Kind, "configured": false, "config": notify.Config{}, "routing": policy})
			continue
		}
		if failed(w, err) {
			return
		}
		c, err := s.vault.Read(kind, raw)
		if failed(w, err) {
			return
		}
		result = append(result, object{"id": kind, "name": dest.Name, "kind": dest.Kind, "configured": true, "config": c.Public(), "destination": c.Destination(dest.Kind), "routing": policy})
	}
	rows, err := tx.Query(`SELECT d.id,t.kind,t.label,d.event,d.state,d.attempts,d.created,d.next_at,d.error,
 COALESCE(d.alarm_id,0),coalesce(s.name,''),coalesce(a.name,''),coalesce(x.category,''),
 CASE WHEN d.state='pending' THEN `+alarmPauseUntil+` ELSE 0 END
 FROM deliveries d JOIN notification_targets t ON t.id=d.channel LEFT JOIN alarms x ON d.alarm_id=x.id LEFT JOIN sources s ON x.source_id=s.id
 LEFT JOIN agents a ON a.id=coalesce(x.agent_id,s.agent_id) ORDER BY d.id DESC LIMIT 50`, now())
	if failed(w, err) {
		return
	}
	defer rows.Close()
	history := []object{}
	for rows.Next() {
		var id, created, next, alarm, pauseUntil int64
		var attempts int
		var kind, name, event, state, reason, source, agent, category string
		if failed(w, rows.Scan(&id, &kind, &name, &event, &state, &attempts, &created, &next, &reason, &alarm, &source, &agent, &category, &pauseUntil)) {
			return
		}
		history = append(history, object{"id": id, "kind": kind, "name": name, "event": event, "state": state, "attempts": attempts, "created": created, "next": next, "error": reason, "alarmId": alarm, "source": source, "agent": agent, "category": category, "pauseUntil": pauseUntil})
	}
	if failed(w, rows.Err()) || failed(w, tx.Commit()) {
		return
	}
	respond(w, object{"channels": result, "history": history})
}

// Only one worker owns a destination at a time. A stalled network request
// never holds a database connection or the worker of a different destination.
func (s *Server) RunNotifications(ctx context.Context) {
	if s.demo || s.notificationsLocked {
		return
	}
	var active sync.Map
	var workers sync.WaitGroup
	defer workers.Wait()
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			due, err := s.dueTargets(ctx)
			if err != nil && ctx.Err() == nil {
				log.Printf("Bildirim kuyruğu: %v", err)
			}
			for _, target := range due {
				if _, busy := active.LoadOrStore(target.ID, true); busy {
					continue
				}
				workers.Go(func() {
					defer active.Delete(target.ID)
					for ctx.Err() == nil {
						sent, err := s.dispatchTarget(ctx, target.Kind, target.ID)
						if err != nil && ctx.Err() == nil {
							log.Printf("Bildirim kuyruğu (%s): %v", target.Kind, err)
						}
						if !sent || err != nil {
							return
						}
						select {
						case <-ctx.Done():
							return
						case <-time.After(150 * time.Millisecond):
						}
					}
				})
			}
			timer.Reset(time.Second)
		}
	}
}

func (s *Server) dueTargets(ctx context.Context) ([]destination, error) {
	at := now()
	rows, err := s.db.QueryContext(ctx, `SELECT t.id,t.kind FROM notification_targets t
 JOIN notification_channels c ON c.kind=t.id
 WHERE t.removed=0 AND t.blocked_until<=? AND EXISTS (
 SELECT 1 FROM deliveries d WHERE d.channel=t.id AND d.revision=c.revision
 AND d.state='pending' AND d.next_at<=? AND (c.enabled=1 OR d.event='test'))`, at, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var targets []destination
	for rows.Next() {
		var d destination
		if err = rows.Scan(&d.ID, &d.Kind); err != nil {
			return nil, err
		}
		targets = append(targets, d)
	}
	return targets, rows.Err()
}

func (s *Server) dispatchTarget(ctx context.Context, kind, target string) (bool, error) {
	type job struct {
		event         notify.Event
		raw           []byte
		attempts      int
		target        string
		source, agent int64
	}
	var jobs []job
	// A scheduled window may start while we wait behind a write. Take the
	// timestamp after acquiring the connection and release it before network I/O.
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return false, err
	}
	at := now()
	limit := 1
	if kind == "telegram" {
		limit = 32
	}
	rows, err := conn.QueryContext(ctx, `SELECT d.channel,d.id,d.event,d.created,
 CASE WHEN d.event='opened' AND d.attempts=0 AND EXISTS (
   SELECT 1 FROM maintenance_windows w WHERE w.agent_id=coalesce(x.agent_id,s.agent_id)
   AND (w.source_id IS NULL OR w.source_id=x.source_id)
   AND d.created BETWEEN w.starts AND w.ends-1 AND (w.stopped=0 OR w.stopped>=d.created)
 ) THEN x.occurrences ELSE d.occurrences END,d.attempts,c.config,coalesce(x.id,0),
 coalesce(x.severity,''),coalesce(s.name,''),coalesce(a.name,''),coalesce(s.id,0),coalesce(a.id,0),coalesce(nullif(x.category,'log'),''),coalesce(di.mount,''),
 coalesce(CASE WHEN d.event='recovered' THEN di.latest_pct ELSE di.open_pct END,0)
 FROM deliveries d JOIN notification_channels c ON c.kind=d.channel AND c.revision=d.revision
 JOIN notification_routing p ON p.kind=c.kind
 JOIN notification_targets dest ON dest.id=c.kind AND dest.removed=0
 LEFT JOIN alarms x ON x.id=d.alarm_id LEFT JOIN sources s ON x.source_id=s.id LEFT JOIN agents a ON a.id=coalesce(x.agent_id,s.agent_id)
 LEFT JOIN disk_incidents di ON di.alarm_id=x.id
 WHERE dest.kind=? AND (?='' OR dest.id=?) AND dest.blocked_until<=? AND d.state='pending' AND (c.enabled=1 OR d.event='test') AND d.next_at<=?
 AND (d.event='test' OR `+routeMatches+`)
 AND NOT EXISTS (SELECT 1`+alarmWindow+`)
 AND NOT EXISTS (SELECT 1 FROM deliveries prior WHERE prior.channel=d.channel AND prior.alarm_id=d.alarm_id
 AND prior.state='pending' AND prior.id<d.id)
 ORDER BY d.next_at,d.id LIMIT ?`, kind, target, target, at, at, at, limit)
	if err != nil {
		conn.Close()
		return false, err
	}
	for rows.Next() {
		var j job
		e := &j.event
		var disk notify.DiskStatus
		if err = rows.Scan(&j.target, &e.ID, &e.Event, &e.Created, &e.Count, &j.attempts, &j.raw, &e.Alarm, &e.Level, &e.Source, &e.Agent, &j.source, &j.agent, &e.Category, &disk.Mount, &disk.Percent); err != nil {
			break
		}
		if disk.Mount != "" {
			e.Disk = &disk
		}
		if len(jobs) > 0 {
			lead := jobs[0]
			if e.Disk != nil || j.target != lead.target || e.Event != "opened" || j.attempts != lead.attempts || e.Created < lead.event.Created-30000 || e.Created > lead.event.Created+30000 {
				continue
			}
		}
		jobs = append(jobs, j)
		if e.Disk != nil || e.Event != "opened" || len(jobs) >= 20 {
			break
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	conn.Close()
	if err != nil {
		return false, err
	}
	if len(jobs) == 0 {
		return false, nil
	}
	if len(jobs) < 3 {
		jobs = jobs[:1]
	}
	lead := jobs[0]
	e, source, agent, attempts := lead.event, lead.source, lead.agent, lead.attempts
	if len(jobs) > 1 {
		e.Summary = len(jobs)
		if s.publicURL != "" {
			e.Link = s.publicURL + "/#alarms?state=all"
		}
		for _, j := range jobs {
			e.AddSource(j.event.Agent, j.event.Source)
			if j.event.Level == "critical" {
				e.Critical++
			}
		}
	} else if e.Alarm > 0 && s.publicURL != "" {
		e.Link = fmt.Sprintf("%s/#alarms?agent=%d", s.publicURL, agent)
		if source != 0 {
			e.Link += fmt.Sprintf("&source=%d", source)
		}
		if e.Category != "" {
			e.Link += "&category=" + e.Category
		}
		e.Link += "&state=all"
	}
	cfg, err := s.vault.Read(lead.target, lead.raw)
	if err != nil {
		return false, err
	}
	sendErr := s.sender.Send(ctx, kind, cfg, e)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	attempts++
	state, reason := "sent", ""
	t := now()
	var finished any = t
	next := t
	var rate notify.RetryAfter
	limited := kind == "telegram" && errors.As(sendErr, &rate)
	if limited {
		state, reason = "pending", rate.Error()
		finished = nil
		next = t + rate.Seconds*1000
		attempts-- // a rate-limit delay does not spend the failure budget
	} else if sendErr != nil {
		state, reason = "failed", sendErr.Error()
		delays := []int64{15000, 60000, 300000}
		if attempts <= len(delays) && e.Event != "test" {
			state = "pending"
			finished = nil
			next = t + delays[attempts-1]
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if limited {
		if _, err = tx.Exec("UPDATE notification_targets SET blocked_until=? WHERE id=?", next, lead.target); err != nil {
			return false, err
		}
	}
	for _, j := range jobs {
		_, err = tx.Exec("UPDATE deliveries SET state=?,attempts=?,next_at=?,finished=?,error=?,occurrences=? WHERE id=? AND state='pending'", state, attempts, next, finished, reason, j.event.Count, j.event.ID)
		if err != nil {
			return false, err
		}
		if state == "failed" && j.event.Event == "opened" {
			_, err = tx.Exec("UPDATE deliveries SET state='cancelled',finished=? WHERE alarm_id=? AND channel=? AND state='pending'", t, j.event.Alarm, j.target)
			if err != nil {
				return false, err
			}
		}
	}
	return true, tx.Commit()
}
