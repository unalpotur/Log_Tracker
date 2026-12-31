package api

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"logscope/internal/logtext"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

type ruleSet struct {
	Normalize       bool            `json:"normalize,omitempty"`
	Multiline       bool            `json:"multiline,omitempty"`
	ExcludeInferred bool            `json:"excludeInferred,omitempty"`
	Mode            string          `json:"mode"`
	Join            string          `json:"join"`
	Groups          []ruleGroup     `json:"groups"`
	Exclude         []ruleCondition `json:"exclude"`
	simple          string
}

type ruleGroup struct {
	Join       string          `json:"join"`
	Conditions []ruleCondition `json:"conditions"`
}

type ruleCondition struct {
	Type  string `json:"type"`
	Value string `json:"value"`
	text  string
	expr  *regexp.Regexp
}

type ruleProblem struct {
	Field   string `json:"field"`
	Message string `json:"error"`
}

func (problem *ruleProblem) send(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(problem)
}

func validLevel(s string) bool {
	return s == "info" || s == "warning" || s == "error" || s == "critical"
}

func (c *ruleCondition) prepare(exclusion bool) string {
	if strings.TrimSpace(c.Value) == "" || len(c.Value) > 256 {
		return "Değer boş olamaz ve 256 baytı geçemez."
	}
	switch c.Type {
	case "contains":
		c.text = logtext.Fold(c.Value)
	case "regex":
		expr, err := regexp.Compile(c.Value)
		if err != nil {
			return "Geçersiz düzenli ifade. Deseni ve parantezleri kontrol edin."
		}
		c.expr = expr
	case "level":
		if exclusion || !validLevel(c.Value) {
			return "Geçersiz seviye koşulu."
		}
	default:
		return "Geçersiz koşul türü."
	}
	return ""
}

func validateSimple(simple string) *ruleProblem {
	if len(simple) > 200 {
		return &ruleProblem{"rule", "Kural en fazla 200 bayt olabilir."}
	}
	return nil
}

// Compile once per submitted draft or nonempty batch, never per log line.
// The same evaluation path serves preview, ingestion and the isolated demo.
func (r *ruleSet) prepare(simple string) *ruleProblem {
	simple = strings.TrimSpace(simple)
	if problem := validateSimple(simple); problem != nil {
		return problem
	}
	r.simple = logtext.Fold(simple)
	if r.Mode == "" {
		r.Mode = "extend"
	}
	if r.Join == "" {
		r.Join = "any"
	}
	if r.Mode != "extend" && r.Mode != "filter" {
		return &ruleProblem{"mode", "Geçersiz kural modu."}
	}
	if r.Mode == "filter" && len(r.Groups) == 0 {
		return &ruleProblem{"mode", "Filtrelemek için en az bir grup ekleyin."}
	}
	if r.Join != "any" && r.Join != "all" {
		return &ruleProblem{"join", "Grup bağlantısı all veya any olmalı."}
	}
	if len(r.Groups) > 6 || len(r.Exclude) > 8 {
		return &ruleProblem{"rules", "En fazla 6 grup ve 8 hariç tutma koşulu ekleyebilirsiniz."}
	}
	if r.Groups == nil {
		r.Groups = []ruleGroup{}
	}
	if r.Exclude == nil {
		r.Exclude = []ruleCondition{}
	}
	for i := range r.Groups {
		g := &r.Groups[i]
		if g.Join == "" {
			g.Join = "all"
		}
		if g.Join != "all" && g.Join != "any" {
			return &ruleProblem{"join", fmt.Sprintf("%d. grup için geçersiz bağlantı.", i+1)}
		}
		if len(g.Conditions) < 1 || len(g.Conditions) > 6 {
			return &ruleProblem{"rules", fmt.Sprintf("%d. grup 1–6 koşul içermeli.", i+1)}
		}
		for j := range g.Conditions {
			if msg := g.Conditions[j].prepare(false); msg != "" {
				return &ruleProblem{fmt.Sprintf("group-%d-%d", i, j), fmt.Sprintf("%d. grup, %d. koşul — %s", i+1, j+1, msg)}
			}
		}
	}
	for i := range r.Exclude {
		if msg := r.Exclude[i].prepare(true); msg != "" {
			return &ruleProblem{fmt.Sprintf("exclude-%d", i), fmt.Sprintf("%d. istisna — %s", i+1, msg)}
		}
	}
	return nil
}

func (c ruleCondition) matches(level, message, lower string) bool {
	switch c.Type {
	case "regex":
		return c.expr.MatchString(message)
	case "level":
		return c.Value == level
	default:
		return strings.Contains(lower, c.text)
	}
}

func (g ruleGroup) matches(level, message, lower string) bool {
	all := g.Join == "all"
	for _, c := range g.Conditions {
		if c.matches(level, message, lower) != all {
			return !all
		}
	}
	return all
}

func (r ruleSet) matches(level, message, lower string) bool {
	if len(r.Groups) == 0 {
		return false
	}
	all := r.Join == "all"
	for _, g := range r.Groups {
		if g.matches(level, message, lower) != all {
			return !all
		}
	}
	return all
}

// Critical alarms remain immediate. A matching error follows the normal
// threshold path exactly once, even if it matches several groups.
func (r ruleSet) decide(level, message string, threshold int) string {
	return r.evaluate(level, message, threshold, true)
}
func (r ruleSet) evaluate(level, message string, threshold int, explicit bool) string {
	if level == "critical" && (explicit || !r.ExcludeInferred) {
		return "critical"
	}
	var lower string
	if r.simple != "" || len(r.Groups)+len(r.Exclude) != 0 {
		lower = logtext.Fold(message)
	}
	for _, c := range r.Exclude {
		if c.matches(level, message, lower) {
			return "excluded"
		}
	}
	if level == "critical" {
		return "critical"
	}
	if r.Mode == "filter" && !r.matches(level, message, lower) {
		return "filtered"
	}
	if level == "error" {
		if threshold > 1 {
			return "threshold"
		}
		return "error"
	}
	if r.Mode == "filter" || (r.simple != "" && strings.Contains(lower, r.simple)) || r.matches(level, message, lower) {
		return "custom"
	}
	return "none"
}

func loadRules(tx *sql.Tx, id int64, simple string) (ruleSet, error) {
	var r ruleSet
	var raw string
	err := tx.QueryRow("SELECT config FROM source_rules WHERE source_id=?", id).Scan(&raw)
	if err == nil {
		if err = json.Unmarshal([]byte(raw), &r); err != nil {
			return r, err
		}
	} else if err != sql.ErrNoRows {
		return r, err
	}
	if p := r.prepare(simple); p != nil {
		return r, errors.New(p.Message)
	}
	return r, nil
}

func saveRules(tx *sql.Tx, id int64, r ruleSet) error {
	var previous string
	err := tx.QueryRow("SELECT config FROM source_rules WHERE source_id=?", id).Scan(&previous)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	var old ruleSet
	if previous != "" {
		if err = json.Unmarshal([]byte(previous), &old); err != nil {
			return err
		}
	}
	if len(r.Groups)+len(r.Exclude) == 0 && !r.Normalize && !r.Multiline && !r.ExcludeInferred {
		if previous == "" {
			return nil
		}
		_, err = tx.Exec("DELETE FROM source_rules WHERE source_id=?", id)
	} else {
		raw, encodeErr := json.Marshal(r)
		if encodeErr != nil {
			return encodeErr
		}
		if previous == string(raw) {
			return nil
		}
		_, err = tx.Exec(`INSERT INTO source_rules(source_id,config) VALUES(?,?)
 ON CONFLICT(source_id) DO UPDATE SET config=excluded.config`, id, string(raw))
	}
	// Start a new window when error eligibility changes. Keep past alerts
	// and archive decisions intact, including for previously saved fragments.
	sameExclusions := slices.EqualFunc(old.Exclude, r.Exclude, func(a, b ruleCondition) bool {
		return a.Type == b.Type && a.Value == b.Value
	})
	if err == nil && (r.Mode == "filter" || old.Mode == "filter" || !sameExclusions) {
		_, err = tx.Exec(`UPDATE source_policies SET after_id=(SELECT coalesce(max(id),0) FROM logs WHERE source_id=?) WHERE source_id=?`, id, id)
	}
	return err
}

// A preview uses only the draft and sample. No source, log, alarm or
// notification is read or changed, even if the sample is critical.
func (s *Server) previewRule(w http.ResponseWriter, req *http.Request) {
	req.Body = http.MaxBytesReader(w, req.Body, 128<<10)
	var input struct {
		Rule    string  `json:"rule"`
		Rules   ruleSet `json:"rules"`
		Level   string  `json:"level"`
		Message string  `json:"message"`
		Policy  *policy `json:"policy"`
	}
	if !parse(w, req, &input) {
		return
	}
	if problem := input.Rules.prepare(input.Rule); problem != nil {
		problem.send(w)
		return
	}
	if strings.TrimSpace(input.Message) == "" || len(input.Message) > 16384 {
		(&ruleProblem{"message", "Örnek mesaj boş olamaz ve 16 KiB sınırını aşamaz."}).send(w)
		return
	}
	if input.Level != "" && !validLevel(input.Level) {
		fail(w, 400, "Örnek mesaj seviyesi geçersiz.")
		return
	}
	threshold := 1
	if input.Policy != nil {
		if !input.Policy.valid() {
			fail(w, 400, "Eşik veya süre değerleri geçersiz.")
			return
		}
		threshold = input.Policy.Threshold
	}
	level, explicit := detectLevel(input.Level, input.Message)
	respond(w, object{"level": level, "decision": input.Rules.evaluate(level, input.Message, threshold, explicit)})
}
