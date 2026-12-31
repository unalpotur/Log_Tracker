package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type panelUser struct {
	identity
	Enabled  bool    `json:"enabled"`
	GroupIDs []int64 `json:"groupIds"`
}

type customerGroup struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	AgentIDs []int64 `json:"agentIds"`
}

func (s *Server) accessList(w http.ResponseWriter, r *http.Request) {
	tx, err := s.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	var version int64
	if failed(w, tx.QueryRow("SELECT version FROM access_state").Scan(&version)) {
		return
	}
	users := []panelUser{{identity: owner, Enabled: true, GroupIDs: []int64{}}}
	rows, err := tx.Query(`SELECT id,username,role,enabled,
 (SELECT json_group_array(group_id) FROM user_groups WHERE user_id=u.id)
 FROM panel_users u ORDER BY username`)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var u panelUser
		var ids []byte
		if failed(w, rows.Scan(&u.ID, &u.Username, &u.Role, &u.Enabled, &ids)) || failed(w, json.Unmarshal(ids, &u.GroupIDs)) {
			return
		}
		users = append(users, u)
	}
	if failed(w, rows.Err()) {
		return
	}
	groups := []customerGroup{}
	rows, err = tx.Query(`SELECT id,name,(SELECT json_group_array(agent_id) FROM customer_agents WHERE group_id=g.id)
 FROM customer_groups g ORDER BY name`)
	if failed(w, err) {
		return
	}
	defer rows.Close()
	for rows.Next() {
		var g customerGroup
		var ids []byte
		if failed(w, rows.Scan(&g.ID, &g.Name, &ids)) || failed(w, json.Unmarshal(ids, &g.AgentIDs)) {
			return
		}
		groups = append(groups, g)
	}
	if failed(w, rows.Err()) || failed(w, tx.Commit()) {
		return
	}
	respond(w, object{"version": version, "users": users, "groups": groups})
}

// Caller holds accessMu. Edits replace a complete membership list. Reject stale dialogs, including
// edits from another tab, before making any change to permissions.
func (s *Server) editAccess(w http.ResponseWriter, r *http.Request, version int64, passwordSet bool, edit func(*sql.Tx, int64, map[int64]bool) (int64, error)) {
	var id int64
	if r.Method != "POST" {
		id = number(r.PathValue("id"))
		if id <= 0 {
			fail(w, 404, "Kayıt bulunamadı.")
			return
		}
	}
	if !s.authorized(r) {
		fail(w, 401, "Yeniden oturum açın.")
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	var next int64
	err = tx.QueryRow("UPDATE access_state SET version=version+1 WHERE version=? RETURNING version", version).Scan(&next)
	if errors.Is(err, sql.ErrNoRows) {
		fail(w, 409, "Erişim ayarları değişti. Pencereyi kapatıp listeyi yenileyin.")
		return
	}
	if failed(w, err) {
		return
	}
	user := strings.Contains(r.Pattern, "/access/users")
	var before, target string
	if id != 0 {
		target, before, err = accessSnapshot(tx, id, user)
		if failed(w, err) {
			return
		}
	}
	revoked := map[int64]bool{}
	id, err = edit(tx, id, revoked)
	var conflict accessConflict
	if errors.As(err, &conflict) {
		fail(w, 409, string(conflict))
		return
	}
	if failed(w, err) {
		return
	}
	detail := before
	if r.Method != "DELETE" {
		name, after, err := accessSnapshot(tx, id, user)
		if failed(w, err) {
			return
		}
		detail = after
		if before != "" {
			if name != target {
				before = target + " · " + before
			}
			if before != after {
				detail = before + " → " + after
			}
			if passwordSet {
				detail += " · Parola yenilendi"
			}
		}
		target = name
	}
	if failed(w, s.commitChange(tx, r, id, target, detail)) {
		return
	}
	s.revoke(revoked)
	respond(w, object{"id": id, "version": next})
}

// Read only the administrative metadata of the affected account or group.
// Include stable IDs even when a name is later reused.
func accessSnapshot(tx *sql.Tx, id int64, user bool) (string, string, error) {
	var name, members string
	if !user {
		err := tx.QueryRow(`SELECT name,coalesce((SELECT group_concat('#'||agent_id,', ' ORDER BY agent_id)
 FROM customer_agents WHERE group_id=g.id),'yok') FROM customer_groups g WHERE id=?`, id).Scan(&name, &members)
		return name, "Ajanlar " + members, err
	}
	var role string
	var enabled bool
	err := tx.QueryRow(`SELECT username,role,enabled,coalesce((SELECT group_concat('#'||group_id,', ' ORDER BY group_id)
 FROM user_groups WHERE user_id=u.id),'yok') FROM panel_users u WHERE id=?`, id).Scan(&name, &role, &enabled, &members)
	label := map[string]string{"admin": "Yönetici", "operator": "Operatör", "viewer": "İzleyici"}[role]
	summary := label + " · Hesap " + onOff(enabled)
	if role != "admin" {
		summary += " · Gruplar " + members
	}
	return name, summary, err
}

type accessConflict string

func (e accessConflict) Error() string { return string(e) }

func validIDs(ids []int64) bool {
	if ids == nil {
		return false
	}
	slices.Sort(ids)
	for i, id := range ids {
		if id <= 0 || (i > 0 && id == ids[i-1]) {
			return false
		}
	}
	return true
}

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,47}$`)

func (s *Server) saveUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version  int64   `json:"version"`
		Username string  `json:"username"`
		Password string  `json:"password"`
		Role     string  `json:"role"`
		Enabled  *bool   `json:"enabled"`
		Groups   []int64 `json:"groupIds"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if !parse(w, r, &req) {
		return
	}
	req.Username = strings.ToLower(strings.TrimSpace(req.Username))
	if !usernamePattern.MatchString(req.Username) || req.Username == owner.Username {
		fail(w, 400, "3–48 karakterlik bir kullanıcı adı girin. İngilizce harf, rakam, nokta, tire ve alt çizgi kullanın. admin adı ayrılmıştır.")
		return
	}
	if req.Enabled == nil || !validIDs(req.Groups) || !slices.Contains([]string{"admin", "operator", "viewer"}, req.Role) || (req.Role == "admin" && len(req.Groups) > 0) {
		fail(w, 400, "Rolü, hesap durumunu ve grup seçimini kontrol edin.")
		return
	}
	if (r.Method == "POST" || req.Password != "") && !validPassword(req.Password) {
		fail(w, 400, passwordHint)
		return
	}
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	// Keep password hashing outside the single SQLite connection.
	var hash []byte
	if req.Password != "" {
		hash = newPasswordHash(req.Password)
	}
	s.editAccess(w, r, req.Version, req.Password != "", func(tx *sql.Tx, id int64, revoked map[int64]bool) (int64, error) {
		var err error
		if id == 0 {
			var exists bool
			if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM panel_users WHERE username=?)", req.Username).Scan(&exists); err != nil {
				return 0, err
			}
			if exists {
				return 0, accessConflict("Bu kullanıcı adı kullanılıyor.")
			}
			err = tx.QueryRow("INSERT INTO panel_users(username,role,enabled,password_hash) VALUES(?,?,?,?) RETURNING id",
				req.Username, req.Role, *req.Enabled, hash).Scan(&id)
		} else {
			if id == actor(r.Context()).ID {
				return 0, accessConflict("Kendi hesabınızın rolünü ve durumunu değiştiremezsiniz.")
			}
			err = tx.QueryRow(`UPDATE panel_users SET role=?,enabled=?,password_hash=coalesce(?,password_hash),revision=revision+1
 WHERE id=? AND username=? RETURNING id`, req.Role, *req.Enabled, hash, id, req.Username).Scan(&id)
			if err == nil {
				_, err = tx.Exec("DELETE FROM user_groups WHERE user_id=?", id)
			}
			revoked[id] = true
		}
		if err != nil {
			return 0, err
		}
		for _, group := range req.Groups {
			var assigned int64
			err = tx.QueryRow("INSERT INTO user_groups SELECT ?,id FROM customer_groups WHERE id=? RETURNING group_id", id, group).Scan(&assigned)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, accessConflict("Seçilen grup bulunamadı.")
			}
			if err != nil {
				return 0, err
			}
		}
		return id, nil
	})
}

func (s *Server) saveGroup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int64   `json:"version"`
		Name    string  `json:"name"`
		Agents  []int64 `json:"agentIds"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	if !parse(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" || utf8.RuneCountInString(req.Name) > 80 || strings.IndexFunc(req.Name, unicode.IsControl) >= 0 || !validIDs(req.Agents) {
		fail(w, 400, "1–80 karakterlik bir grup adı girin ve ajan seçimini kontrol edin.")
		return
	}
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	s.editAccess(w, r, req.Version, false, func(tx *sql.Tx, id int64, revoked map[int64]bool) (int64, error) {
		var exists bool
		err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM customer_groups WHERE name=? AND id<>?)", req.Name, id).Scan(&exists)
		if err != nil {
			return 0, err
		}
		if exists {
			return 0, accessConflict("Bu grup adı kullanılıyor.")
		}
		if id == 0 {
			err = tx.QueryRow("INSERT INTO customer_groups(name) VALUES(?) RETURNING id", req.Name).Scan(&id)
		} else {
			err = tx.QueryRow("UPDATE customer_groups SET name=? WHERE id=? RETURNING id", req.Name, id).Scan(&id)
		}
		if err != nil {
			return 0, err
		}
		var previous []byte
		if err = tx.QueryRow("SELECT json_group_array(agent_id) FROM customer_agents WHERE group_id=?", id).Scan(&previous); err != nil {
			return 0, err
		}
		var before []int64
		if err = json.Unmarshal(previous, &before); err != nil {
			return 0, err
		}
		slices.Sort(before)
		if slices.Equal(before, req.Agents) {
			return id, nil
		}
		if _, err = tx.Exec("DELETE FROM customer_agents WHERE group_id=?", id); err != nil {
			return 0, err
		}
		for _, agent := range req.Agents {
			var assigned int64
			err = tx.QueryRow(`INSERT OR IGNORE INTO customer_agents SELECT id,? FROM agents WHERE id=? RETURNING agent_id`, id, agent).Scan(&assigned)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, accessConflict("Ajan bulunamadı veya başka bir müşteri grubunda. Önce eski gruptan çıkarın.")
			}
			if err != nil {
				return 0, err
			}
		}
		// Evaluate the completed membership change, not the temporary empty
		// group between the DELETE and INSERTs above.
		if _, err = cancelUnrouted(tx); err != nil {
			return 0, err
		}
		rows, err := tx.Query("UPDATE panel_users SET revision=revision+1 WHERE id IN (SELECT user_id FROM user_groups WHERE group_id=?) RETURNING id", id)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		for rows.Next() {
			var uid int64
			if err = rows.Scan(&uid); err != nil {
				return 0, err
			}
			revoked[uid] = true
		}
		return id, rows.Err()
	})
}

func (s *Server) removeAccess(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version int64 `json:"version"`
	}
	if !parse(w, r, &req) {
		return
	}
	s.accessMu.Lock()
	defer s.accessMu.Unlock()
	s.editAccess(w, r, req.Version, false, func(tx *sql.Tx, id int64, revoked map[int64]bool) (int64, error) {
		if r.Pattern == "DELETE /api/v1/access/users/{id}" {
			var enabled bool
			if err := tx.QueryRow("SELECT enabled FROM panel_users WHERE id=?", id).Scan(&enabled); err != nil {
				return 0, err
			}
			if enabled || id == actor(r.Context()).ID {
				return 0, accessConflict("Yalnızca devre dışı hesaplar silinebilir.")
			}
			revoked[id] = true
			_, err := tx.Exec("DELETE FROM panel_users WHERE id=?", id)
			return id, err
		}
		var used bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM customer_agents WHERE group_id=?) OR EXISTS(SELECT 1 FROM user_groups WHERE group_id=?)`, id, id).Scan(&used); err != nil {
			return 0, err
		}
		if used {
			return 0, accessConflict("Önce gruptaki ajanları ve kullanıcı üyeliklerini kaldırın.")
		}
		if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM notification_routes WHERE group_id=?)", id).Scan(&used); err != nil {
			return 0, err
		}
		if used {
			return 0, accessConflict("Önce Bildirimler ekranında bu gruba bağlı yönlendirme kurallarını kaldırın.")
		}
		err := tx.QueryRow("DELETE FROM customer_groups WHERE id=? RETURNING id", id).Scan(&id)
		return id, err
	})
}
