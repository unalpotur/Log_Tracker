package api

import (
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"time"

	"logscope/internal/model"
)

// Demo identities and records only exist in a disposable in-memory database.
func (s *Server) seed() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	t := now()
	machines := []string{"api-prod-01", "db-prod-01", "edge-proxy", "jobs-worker", "monitoring", "staging-01"}
	srcNames := []string{"nginx.service", "ssh.service", "cron.service", "redis-server.service", "systemd-resolved.service", "docker.service", "postgresql.service", "rsyslog.service", "api-gateway", "auth-service", "metrics-exporter", "task-runner", "cache", "registry"}
	details := []string{"NGINX HTTP Server", "OpenBSD Secure Shell server", "Regular background processing", "Redis in-memory data store", "Network name resolution", "Docker Application Container Engine", "PostgreSQL RDBMS", "System Logging Service", "gateway:2.8", "auth:1.4", "prom/node-exporter", "worker:4.1", "redis:7", "registry:2"}
	messages := []string{"GET /health HTTP/1.1 200", "Session opened for user deploy", "Scheduled backup completed", "Background saving terminated with success", "Cache statistics refreshed", "Container health check passed", "Checkpoint complete", "Journal files rotated", "GET /v1/orders 200 14ms", "Token validation succeeded", "Metrics scrape completed", "Job finished in 48 ms", "Snapshot saved on disk", "Manifest pushed"}
	type item struct {
		src int64
		e   model.Event
	}
	var logs []item
	rng := rand.New(rand.NewPCG(154, 581))
	for i, name := range machines {
		seen := t - int64(i+1)*1000
		if i == 5 {
			seen = t - 17*60000
		}
		_, err = tx.Exec("INSERT INTO agents(id,name,token_hash,host,ip,last_seen) VALUES(?,?,?,?,?,?)", i+1, name, digest(secret()), name, fmt.Sprintf("10.20.0.%d", 11+i), seen)
		if err != nil {
			return err
		}
		n := len(srcNames) - i%4
		for j := 0; j < n; j++ {
			kind, key, state := "service", srcNames[j], "running"
			if j >= 8 {
				kind = "docker"
				key = fmt.Sprintf("%x", digest(name+"/"+srcNames[j]))
			}
			if j == n-1 {
				state = "exited"
			}
			tracked := j == 0 || j == 8 || j == 6 || j == 1 || j == 3 || j == 9 || j == i+2
			sid := int64((i+1)*100 + j)
			_, err = tx.Exec(`INSERT INTO sources(id,agent_id,kind,key,name,detail,state,tracked,since,cursor) VALUES(?,?,?,?,?,?,?,?,?,?)`, sid, i+1, kind, key, srcNames[j], details[j], state, tracked, t-24*hour, seen)
			if err != nil {
				return err
			}
			if !tracked {
				continue
			}
			if srcNames[j] == "api-gateway" {
				if err = rememberCompose(tx, sid, model.Compose{Project: "gateway", Service: "api"}); err != nil {
					return err
				}
				_, err = tx.Exec(`INSERT INTO docker_replacements(source_id,old_key,new_key,old_name,new_name,method,changed_at)
 VALUES(?,?,?,?,?,'compose',?)`, sid, fmt.Sprintf("%x", digest(name+"/previous")), key, "gateway-api-1", srcNames[j], t-2*hour)
				if err != nil {
					return err
				}
			}
			for k := range 96 {
				freq := 2 + int(1.5*math.Sin(float64(k)*.18)+rng.Float64()*1.5+4*math.Exp(-math.Pow((float64(k)-63)/4, 2))+2*math.Exp(-math.Pow((float64(k)-26)/3, 2)))
				for m := range freq {
					at := t - 24*hour + int64(k)*900000 + rng.Int64N(900000)
					if at >= seen {
						continue
					}
					level, msg := "info", messages[j]
					if rng.IntN(24) == 0 {
						level = "warning"
						msg = "Request duration exceeded 500 ms"
					}
					logs = append(logs, item{sid, model.Event{UID: fmt.Sprintf("%d/%d", k, m), At: at, Level: level, Message: msg}})
				}
			}
		}
	}
	for i, a := range []struct {
		sid        int64
		msg, level string
		n          int
		ago        int64
	}{
		{108, "Upstream connection refused", "error", 12, 23},
		{206, "Database connection limit exceeded", "critical", 6, 132},
		{300, "Client request timed out", "error", 4, 432},
		{409, "Authentication service unavailable", "error", 3, 1061},
	} {
		for k := range a.n {
			logs = append(logs, item{a.sid, model.Event{UID: fmt.Sprintf("e%d-%d", i, k), At: t - (a.ago+int64(k)*47)*1000, Message: a.msg, Level: a.level}})
		}
	}
	sort.Slice(logs, func(i, j int) bool { return logs[i].e.At < logs[j].e.At })
	for _, l := range logs {
		if err = store(tx, l.src, ruleSet{}, policy{}, l.e); err != nil {
			return err
		}
	}
	if err = openOffline(tx, t); err != nil {
		return err
	}
	return tx.Commit()
}

// DemoTick never contacts a host. Simulated updates only target selected sample sources.
func (s *Server) DemoTick(t time.Time) error {
	if !s.demo {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec("UPDATE agents SET last_seen=?-id*1000 WHERE id BETWEEN 1 AND 5", t.UnixMilli()); err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE sources SET cursor=? WHERE tracked=1 AND agent_id BETWEEN 1 AND 5", t.UnixMilli()); err != nil {
		return err
	}
	var id int64
	var rule string
	rows, err := tx.Query("SELECT id,rule FROM sources WHERE tracked=1 AND agent_id BETWEEN 1 AND 5 ORDER BY id")
	if err != nil {
		return err
	}
	var active []int64
	rules := map[int64]string{}
	for rows.Next() {
		if err = rows.Scan(&id, &rule); err != nil {
			rows.Close()
			return err
		}
		active = append(active, id)
		rules[id] = rule
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	if len(active) > 0 {
		id = active[int(t.Unix()/5)%len(active)]
		p, err := loadPolicy(tx, id)
		if err != nil {
			return err
		}
		matcher, err := loadRules(tx, id, rules[id])
		if err != nil {
			return err
		}
		if err = store(tx, id, matcher, p, model.Event{At: t.UnixMilli() - 1, UID: fmt.Sprint(t.UnixMilli()), Message: "INFO Health check completed in 12 ms"}); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err == nil && len(active) > 0 {
		s.wakeStreams()
	}
	return err
}
