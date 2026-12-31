package api

import (
	"database/sql"
	"net/http"
	"strings"
	"time"
)

// Only a committed inventory with at least one service can promote a key.
// An in-flight SSH restart can still roll back, so ignore the replacement
// until the remote script has confirmed the restart or the connection broke.
const eligibleKey = `SELECT k.agent_id FROM agent_key_changes k
 JOIN agent_jobs j ON j.id=k.job_id AND j.agent_id=k.agent_id
 WHERE j.action='rotate' AND j.stage IN ('inventory','pending','interrupted') AND k.token_hash=? AND k.expires>?`

func (s *Server) prepareKey(job installation, key []byte) error {
	_, err := s.db.Exec(`INSERT INTO agent_key_changes(agent_id,job_id,token_hash,expires) VALUES(?,?,?,?)
 ON CONFLICT(agent_id) DO UPDATE SET job_id=excluded.job_id,token_hash=excluded.token_hash,expires=excluded.expires`,
		job.AgentID, job.ID, key, time.Now().Add(10*time.Minute).UnixMilli())
	return err
}

func promoteKey(tx *sql.Tx, r *http.Request, id int64) error {
	h := digest(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	_, err := tx.Exec(`UPDATE agents SET token_hash=? WHERE id=? AND id IN (`+eligibleKey+")", h, id, h, now())
	return err
}

// Older installations have no recorded permissions. A nil field never
// overwrites the independently selected permission for the other device.
func saveAccess(tx *sql.Tx, id int64, docker, nvidia *bool) error {
	_, err := tx.Exec(`INSERT INTO agent_access(agent_id,docker,nvidia) VALUES(?,?,?)
 ON CONFLICT(agent_id) DO UPDATE SET docker=coalesce(excluded.docker,docker),nvidia=coalesce(excluded.nvidia,nvidia)`,
		id, docker, nvidia)
	if err == nil && nvidia != nil && !*nvidia {
		err = stopGPUHealth(tx, id)
	}
	if err != nil || docker == nil || *docker {
		return err
	}
	// Preserve the watch and cursor, stop reporting an intentional loss of
	// Docker visibility as a container outage.
	rows, err := tx.Query(`SELECT s.id FROM sources s LEFT JOIN source_health h ON h.source_id=s.id
 WHERE s.agent_id=? AND s.kind='docker' AND s.tracked=1 AND
 (h.down_since>0 OR EXISTS(SELECT 1 FROM alarms x WHERE x.source_id=s.id AND category='container_down' AND resolved IS NULL))`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var src int64
		if err = rows.Scan(&src); err != nil {
			return err
		}
		ids = append(ids, src)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, src := range ids {
		if err = stopSourceHealth(tx, src); err != nil {
			return err
		}
	}
	return nil
}

func recordAccess(tx *sql.Tx, id int64, raw string) error {
	switch raw {
	case "true,true", "true,false", "false,true", "false,false":
		docker, nvidia := strings.HasPrefix(raw, "true,"), strings.HasSuffix(raw, ",true")
		return saveAccess(tx, id, &docker, &nvidia)
	}
	return nil
}

func setJobAccess(tx *sql.Tx, id int64, action string) error {
	enabled := strings.HasSuffix(action, "_on")
	switch action {
	case "docker_on", "docker_off":
		return saveAccess(tx, id, &enabled, nil)
	case "nvidia_on", "nvidia_off":
		return saveAccess(tx, id, nil, &enabled)
	}
	return nil
}

// Require a fresh sync after the script finished. A permission change never
// silently upgrades an agent, including a pre-versioned installation.
func (s *Server) verifiedAccess(id int64, action string, after int64, key []byte) (bool, error) {
	var ok bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM agents a JOIN agent_state st ON a.id=st.agent_id
 LEFT JOIN agent_access p ON p.agent_id=a.id WHERE a.id=? AND st.removed=0 AND st.synced>=?
 AND EXISTS(SELECT 1 FROM sources WHERE agent_id=a.id AND present=1 AND kind='service')
 AND CASE ?
 WHEN 'rotate' THEN a.token_hash=?
 WHEN 'nvidia_on' THEN p.nvidia=1
 WHEN 'nvidia_off' THEN p.nvidia=0
 WHEN 'docker_on' THEN p.docker=1 AND a.issue=''
 WHEN 'docker_off' THEN p.docker=0 AND NOT EXISTS(SELECT 1 FROM sources WHERE agent_id=a.id AND kind='docker' AND present=1)
 ELSE 0 END)`, id, after, action, key).Scan(&ok)
	return ok, err
}
