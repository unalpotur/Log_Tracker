package api

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"logscope/internal/model"
)

type kubePolicy struct {
	Delay    int64 `json:"delaySeconds"`
	Restarts int   `json:"restartLimit"`
}

func saveKubeResource(tx *sql.Tx, id int64, r *model.KubeResource, at int64) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO kube_sources(source_id,resource,observed) VALUES(?,?,?)
    ON CONFLICT(source_id) DO UPDATE SET resource=excluded.resource,observed=excluded.observed`, id, string(data), at)
	return err
}

type kubeObservation struct {
	id             int64
	present, muted bool
	resource       model.KubeResource
	policy         kubePolicy
}

// A missing object is only evidence of deletion after a complete inventory.
// Partial authorization or a network failure must not close existing alarms.
func checkKubernetes(tx *sql.Tx, agent, at int64, cluster *model.KubeCluster) error {
	if cluster == nil {
		return nil
	}
	rows, err := tx.Query(`SELECT s.id,s.present,coalesce(p.muted,0),k.resource,k.delay_seconds,k.restart_limit
    FROM sources s JOIN kube_sources k ON k.source_id=s.id
    LEFT JOIN source_health h ON h.source_id=s.id LEFT JOIN source_policies p ON p.source_id=s.id
    WHERE s.agent_id=? AND s.tracked=1 AND coalesce(h.enabled,1)=1`, agent)
	if err != nil {
		return err
	}
	defer rows.Close()
	var tracked []kubeObservation
	for rows.Next() {
		var o kubeObservation
		var data string
		if err = rows.Scan(&o.id, &o.present, &o.muted, &data, &o.policy.Delay, &o.policy.Restarts); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(data), &o.resource); err != nil {
			return err
		}
		if cluster.Includes(o.resource) {
			tracked = append(tracked, o)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, o := range tracked {
		if err = o.apply(tx, at); err != nil {
			return err
		}
	}
	return nil
}

func (o kubeObservation) problems() map[string]string {
	if !o.present {
		return map[string]string{"ResourceMissing": "İzlenen Kubernetes kimliği envanterde bulunamadı."}
	}
	r := o.resource
	issues := map[string]string{}
	for _, reason := range r.Issues {
		switch reason {
		case "ReplicaUnavailable":
			issues[reason] = fmt.Sprintf("Hazır replika sayısı hedefin altında (%d/%d).", r.Ready, r.Desired)
		case "NodeNotReady":
			issues[reason] = "Düğüm hazır değil."
		case "Pending":
			issues[reason] = "Pod veya konteyner bekliyor."
		case "OOMKilled":
			issues[reason] = "Konteyner bellek yetersizliği nedeniyle sonlandırıldı."
		case "CrashLoopBackOff":
			issues[reason] = "Konteyner art arda kapanıyor."
		case "ImagePullBackOff":
			issues[reason] = "Konteyner imajı indirilemiyor."
		case "Failed":
			issues[reason] = "Pod veya konteyner hata ile durdu."
		}
	}
	if r.RecentRestarts >= o.policy.Restarts {
		issues["FrequentRestarts"] = fmt.Sprintf("Bir konteyner son 5 dakikada %d kez yeniden başladı (eşik %d).", r.RecentRestarts, o.policy.Restarts)
	}
	return issues
}

type kubeTimer struct {
	started, last int64
	alarm         sql.NullInt64
}

func (o kubeObservation) apply(tx *sql.Tx, at int64) error {
	rows, err := tx.Query("SELECT reason,started,last_seen,alarm_id FROM kube_health WHERE source_id=?", o.id)
	if err != nil {
		return err
	}
	defer rows.Close()
	timers := map[string]kubeTimer{}
	for rows.Next() {
		var reason string
		var t kubeTimer
		if err = rows.Scan(&reason, &t.started, &t.last, &t.alarm); err != nil {
			return err
		}
		timers[reason] = t
	}
	if err = rows.Err(); err != nil {
		return err
	}
	problems := o.problems()
	for reason, t := range timers {
		if _, ok := problems[reason]; ok {
			continue
		}
		if t.alarm.Valid {
			if err = closeAlarm(tx, t.alarm.Int64, "recovered"); err != nil {
				return err
			}
		}
		if _, err = tx.Exec("DELETE FROM kube_health WHERE source_id=? AND reason=?", o.id, reason); err != nil {
			return err
		}
	}
	for reason, description := range problems {
		t := timers[reason]
		if t.started == 0 || !t.alarm.Valid && at-t.last >= offlineAfter {
			t.started = at
		}
		var delay int64
		switch reason {
		case "Pending", "NodeNotReady", "ReplicaUnavailable", "ResourceMissing":
			delay = o.policy.Delay * 1000
		}
		message := reason + " · " + description
		if t.alarm.Valid {
			_, err = tx.Exec("UPDATE alarms SET last_seen=?,message=? WHERE id=?", at, message, t.alarm.Int64)
			if err != nil {
				return err
			}
		} else if at-t.started >= delay {
			err = tx.QueryRow(`INSERT INTO alarms(source_id,category,fingerprint,severity,message,first_seen,last_seen)
            VALUES(?,'kubernetes',?,'error',?,?,?) RETURNING id`, o.id, digest("kubernetes:"+reason), message, t.started, at).Scan(&t.alarm)
			if err != nil {
				return err
			}
			if !o.muted {
				if err = enqueue(tx, t.alarm.Int64, "opened", 1, 0); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(`INSERT INTO kube_health(source_id,reason,started,last_seen,alarm_id) VALUES(?,?,?,?,?)
        ON CONFLICT(source_id,reason) DO UPDATE SET started=excluded.started,last_seen=excluded.last_seen,alarm_id=excluded.alarm_id`, o.id, reason, t.started, at, t.alarm)
		if err != nil {
			return err
		}
	}
	return nil
}
