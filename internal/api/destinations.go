package api

import (
	"database/sql"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"logscope/internal/notify"
)

type destination struct {
	ID   string
	Kind string
	Name string
}

func (d destination) title() string {
	name := channelNames[d.Kind]
	if d.Name != "" {
		name += " · " + d.Name
	}
	return name
}
func findDestination(tx *sql.Tx, id string) (destination, error) {
	d := destination{ID: id}
	err := tx.QueryRow("SELECT kind,label FROM notification_targets WHERE id=? AND removed=0", id).Scan(&d.Kind, &d.Name)
	return d, err
}
func destinations(tx *sql.Tx) ([]destination, error) {
	rows, err := tx.Query("SELECT id,kind,label FROM notification_targets WHERE removed=0 ORDER BY rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []destination
	for rows.Next() {
		var d destination
		if err = rows.Scan(&d.ID, &d.Kind, &d.Name); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

func (s *Server) createDestination(w http.ResponseWriter, r *http.Request) {
	if s.notificationsLocked || s.demo {
		fail(w, 503, "Bildirim ayarları kullanılamıyor.")
		return
	}
	var input struct {
		Kind   string        `json:"kind"`
		Name   string        `json:"name"`
		Config notify.Config `json:"config"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	if !parse(w, r, &input) {
		return
	}
	d := destination{ID: secret(), Kind: input.Kind, Name: strings.TrimSpace(input.Name)}
	if channelNames[d.Kind] == "" || d.Name == "" || utf8.RuneCountInString(d.Name) > 48 || strings.IndexFunc(d.Name, unicode.IsControl) != -1 {
		fail(w, 400, "Kanal türünü ve 1–48 karakterlik hedef adını kontrol edin.")
		return
	}
	cfg, err := input.Config.Merge(d.Kind, notify.Config{})
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	sealed, err := s.vault.Seal(d.ID, cfg)
	if failed(w, err) {
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	var duplicate bool
	if failed(w, tx.QueryRow("SELECT EXISTS(SELECT 1 FROM notification_targets WHERE kind=? AND label=? COLLATE NOCASE AND removed=0)", d.Kind, d.Name).Scan(&duplicate)) {
		return
	}
	if duplicate {
		fail(w, 409, "Bu kanalda aynı adlı bir hedef var.")
		return
	}
	if _, err = tx.Exec("INSERT INTO notification_targets(id,kind,label) VALUES(?,?,?)", d.ID, d.Kind, d.Name); failed(w, err) {
		return
	}
	// A new customer destination starts with no permitted alarms.
	if _, err = tx.Exec("INSERT INTO notification_routing(kind,mode) VALUES(?,'filtered')", d.ID); failed(w, err) {
		return
	}
	if _, err = tx.Exec("INSERT INTO notification_channels(kind,enabled,revision,config) VALUES(?,?,1,?)", d.ID, cfg.Enabled, sealed); failed(w, err) {
		return
	}
	if failed(w, s.commitChange(tx, r, 0, d.title(), "Yeni hedef · Yönlendirme bekleniyor")) {
		return
	}
	respond(w, object{"id": d.ID})
}
