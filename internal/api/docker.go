package api

import (
	"database/sql"
	"net/http"

	"logscope/internal/model"
)

func rememberCompose(tx *sql.Tx, id int64, c model.Compose) error {
	// The labels are immutable for a Docker ID. An older agent may later
	// report the same ID without labels, which must not weaken the match.
	_, err := tx.Exec(`INSERT INTO docker_tracking(source_id,project,service,one_off) VALUES(?,?,?,?)
 ON CONFLICT(source_id) DO UPDATE SET project=excluded.project,service=excluded.service,one_off=excluded.one_off
 WHERE project='' AND service='' AND one_off=0`, id, c.Project, c.Service, c.OneOff)
	return err
}

type container struct {
	id                       int64
	key, name, detail, state string
	compose                  model.Compose
	shared                   bool
}

func (c container) service() bool {
	return c.compose.Project != "" && c.compose.Service != "" && !c.compose.OneOff
}

type dockerInventory struct {
	names    map[string][]*container
	services map[model.Compose][]*container
}

const ambiguous = "Birden fazla konteyner eşleşti. Otomatik geçiş bekletiliyor."

func (inv dockerInventory) match(old *container) (*container, string, string) {
	if old.compose.OneOff {
		return nil, "", "Tek seferlik Compose görevi yalnızca kendi kimliğiyle takip edilir."
	}
	candidates, method := inv.names[old.name], "name"
	if old.service() {
		candidates, method = inv.services[old.compose], "compose"
		if len(candidates) == 0 && len(inv.names[old.name]) > 0 {
			return nil, "", "Aynı adlı konteynerin Compose projesi ve servisi doğrulanamadı."
		}
	}
	if len(candidates) == 0 {
		return nil, "", ""
	}
	if len(candidates) > 1 {
		return nil, "", ambiguous
	}
	next := candidates[0]
	if next.compose.OneOff {
		return nil, "", "Tek seferlik Compose görevine geçilmedi."
	}
	if next.service() && len(inv.services[next.compose]) > 1 {
		return nil, "", ambiguous
	}
	// If a replica disappears, the sole survivor is not its replacement.
	if old.shared && old.name != next.name {
		return nil, "", "Bu servis daha önce birden fazla konteynerle çalıştı. Aynı adlı konteyner bekleniyor."
	}
	return next, method, ""
}

// Reconcile one authenticated agent's complete snapshot, before evaluating
// health or building watches. Resolve all claims before changing any key.
func reconcileDocker(tx *sql.Tx, agent, at int64, pending, deferred map[int64]bool) error {
	rows, err := tx.Query(`SELECT s.id,s.key,s.name,s.detail,s.state,s.present,coalesce(d.automatic,1),
 coalesce(d.project,''),coalesce(d.service,''),coalesce(d.one_off,0),coalesce(d.shared,0)
 FROM sources s LEFT JOIN docker_tracking d ON d.source_id=s.id
 WHERE s.agent_id=? AND s.kind='docker' AND (s.present=1 OR s.tracked=1)`, agent)
	if err != nil {
		return err
	}
	defer rows.Close()
	inv := dockerInventory{map[string][]*container{}, map[model.Compose][]*container{}}
	var missing []*container
	for rows.Next() {
		c := new(container)
		var present, automatic bool
		if err = rows.Scan(&c.id, &c.key, &c.name, &c.detail, &c.state, &present, &automatic, &c.compose.Project, &c.compose.Service, &c.compose.OneOff, &c.shared); err != nil {
			return err
		}
		if present {
			inv.names[c.name] = append(inv.names[c.name], c)
			if c.service() {
				inv.services[c.compose] = append(inv.services[c.compose], c)
			}
		} else if automatic {
			missing = append(missing, c)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, group := range inv.services {
		for _, c := range group {
			if shared := len(group) > 1; shared != c.shared {
				if _, err = tx.Exec("UPDATE docker_tracking SET shared=? WHERE source_id=?", shared, c.id); err != nil {
					return err
				}
			}
		}
	}
	type claim struct {
		old, next     *container
		method, issue string
	}
	var claims []claim
	owners := map[int64]int{}
	for _, old := range missing {
		next, method, issue := inv.match(old)
		claims = append(claims, claim{old, next, method, issue})
		if next != nil {
			owners[next.id]++
		}
	}
	for _, m := range claims {
		if m.next != nil {
			if owners[m.next.id] > 1 {
				m.issue = "Birden fazla takip aynı konteynerle eşleşti. Otomatik geçiş bekletiliyor."
			} else if pending[m.old.id] {
				// Rebind only after the old physical ID has been drained.
				deferred[m.old.id] = true
				m.issue = "Önceki konteynerin yerel log kuyruğu aktarılıyor."
			} else {
				ok, err := replaceDocker(tx, m.old, m.next, m.method, at)
				if err != nil {
					return err
				}
				if ok {
					continue
				}
				m.issue = "Eşleşen konteynerin kendi takibi, geçmişi veya ayarları var. Otomatik geçiş bekletiliyor."
			}
		}
		if _, err = tx.Exec("UPDATE sources SET issue=? WHERE id=?", m.issue, m.old.id); err != nil {
			return err
		}
	}
	return nil
}

// Only consume an unused inventory entry. Keep the original logical source
// and every FK, including its logs, alarm history, policy and pending health.
func replaceDocker(tx *sql.Tx, old, next *container, method string, at int64) (bool, error) {
	r, err := tx.Exec(`DELETE FROM sources WHERE id=? AND tracked=0 AND since=0 AND cursor=0 AND rule=''
 AND NOT EXISTS(SELECT 1 FROM docker_tracking WHERE source_id=sources.id AND automatic=0)
 AND NOT EXISTS(SELECT 1 FROM source_policies WHERE source_id=sources.id)
 AND NOT EXISTS(SELECT 1 FROM source_rules WHERE source_id=sources.id)
 AND NOT EXISTS(SELECT 1 FROM source_health WHERE source_id=sources.id)
 AND NOT EXISTS(SELECT 1 FROM logs WHERE source_id=sources.id)
 AND NOT EXISTS(SELECT 1 FROM alarms WHERE source_id=sources.id)
 AND NOT EXISTS(SELECT 1 FROM docker_replacements WHERE source_id=sources.id)`, next.id)
	if err != nil {
		return false, err
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return false, err
	}
	_, err = tx.Exec(`UPDATE sources SET key=?,name=?,detail=?,state=?,present=1,issue='' WHERE id=?`, next.key, next.name, next.detail, next.state, old.id)
	if err != nil {
		return false, err
	}
	if next.compose != (model.Compose{}) {
		if err = rememberCompose(tx, old.id, next.compose); err != nil {
			return false, err
		}
	}
	_, err = tx.Exec(`INSERT INTO docker_replacements(source_id,old_key,new_key,old_name,new_name,method,changed_at,retired_id)
 VALUES(?,?,?,?,?,?,?,?)`, old.id, old.key, next.key, old.name, next.name, method, at, next.id)
	return err == nil, err
}

func (s *Server) replacements(w http.ResponseWriter, r *http.Request) {
	id, before := number(r.PathValue("id")), number(r.URL.Query().Get("before"))
	if r.URL.Query().Has("before") && before < 1 {
		fail(w, 400, "Geçersiz geçmiş konumu.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	var exists int
	if failed(w, tx.QueryRow("SELECT 1 FROM sources WHERE id=? AND kind='docker'"+agentScope(r.Context(), "agent_id"), id).Scan(&exists)) {
		return
	}
	const limit = 20
	rows, err := tx.Query(`SELECT id,old_key,new_key,old_name,new_name,method,changed_at
 FROM docker_replacements WHERE source_id=? AND (?=0 OR id<?) ORDER BY id DESC LIMIT ?`, id, before, before, limit+1)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	changes := []object{}
	for rows.Next() {
		var change, at int64
		var oldKey, newKey, oldName, newName, method string
		if failed(w, rows.Scan(&change, &oldKey, &newKey, &oldName, &newName, &method, &at)) {
			return
		}
		changes = append(changes, object{"id": change, "oldKey": oldKey, "newKey": newKey, "oldName": oldName, "newName": newName, "method": method, "at": at})
	}
	if !failed(w, rows.Err()) && !failed(w, tx.Commit()) {
		respond(w, object{"rows": changes[:min(len(changes), limit)], "more": len(changes) > limit})
	}
}
