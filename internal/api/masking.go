package api

import (
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
)

type masking struct {
	Version     int64    `json:"version"`
	Credentials bool     `json:"credentials"`
	Email       bool     `json:"email"`
	Fields      []string `json:"fields"`
}

type masker struct {
	credentials bool
	email       bool
	custom      *regexp.Regexp
}

var (
	fieldName    = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,47}$`)
	secretValues = valuePattern(`(?:[\p{L}\p{N}_.-]+[_.-]pass|(?:[\p{L}\p{N}_.-]+[_.-])?(?:password|passwd|passphrase|pwd|parola|ş[iİ]fre|(?:secret|encryption|signing)[-_]?key|pgpassword|(?:x[-_]?)?api[-_]?key|(?:(?:access|refresh|id|auth|api)[-_]?)?token|(?:client[-_]?)?secret|(?:proxy-)?authorization|private[-_]?key|access[-_]?key(?:[-_]?id)?))|(?-i:[a-zA-Z0-9_.-]+(?:Password|Passwd|Token|Secret|PrivateKey|AccessKey|ApiKey))`)
	jwtValue     = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[a-zA-Z0-9_-]+`)
	awsID        = regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	// MySQL tools take a password only right after -p and read the next word as
	// a database name. People still type passwords there, so hide that word too.
	// Keep options, redirects, absolute paths and port mappings of other
	// commands readable, as in "docker run --name mysql -p 3306:3306".
	mysqlShort   = regexp.MustCompile(`(\b(?i:mysql|mariadb)[a-zA-Z-]*\b[^\r\n;|]*?[ \t]-p)(?:([ \t]*)(?:"(?:[^"\\\r\n]|\\.)*(?:"|$)|'(?:[^'\\\r\n]|\\.)*(?:'|$))|[^\s;|]+|([ \t]+)(?:[^\s;|&<>/\d.-][^\s;|]*|[\d.]+(?:[^\s;|:\d.][^\s;|]*|([\s;|]|$))))`)
	authScheme   = regexp.MustCompile(`(?i)(\b(?:bearer|basic)[ \t]+)[a-z0-9._~+/=-]+`)
	userinfo     = regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://)[^/@\s?#]+@`)
	emailAddress = regexp.MustCompile(`(?i)[a-z0-9.!#$%'*+/^_{|}~-]+@[a-z0-9-]+(?:\.[a-z0-9-]+)+`)
)

// Match literal field names, with optional JSON/shell quotes. Keep the key,
// delimiter and value quotes intact. Handle escaped quotes and truncated lines.
func valuePattern(names string) *regexp.Regexp {
	return regexp.MustCompile(`(?is)((?:^|[^\p{L}\p{N}_.-])(?:--)?(?:` + names + `)["']?\s*[:=]\s*)(?:(")(?:[^"\\]|\\.)*(?:"|\\?$)|(')(?:[^'\\]|\\.)*(?:'|\\?$)|(?:(?:bearer|basic|token)[ \t]+)?[^\s,;&}\]"']+)`)
}

func (m masking) compile() (masker, error) {
	result := masker{credentials: m.Credentials, email: m.Email}
	if len(m.Fields) > 16 {
		return masker{}, errors.New("En fazla 16 ek alan adı girebilirsiniz.")
	}
	names := make([]string, 0, len(m.Fields))
	seen := map[string]bool{}
	for _, field := range m.Fields {
		if !fieldName.MatchString(field) {
			return masker{}, errors.New("Alan adları harf veya alt çizgiyle başlamalı. En fazla 48 İngilizce harf, sayı, nokta, kısa çizgi veya alt çizgi kullanın.")
		}
		name := strings.ToLower(field)
		if seen[name] {
			return masker{}, errors.New("Aynı alan adını yalnızca bir kez girin.")
		}
		seen[name] = true
		names = append(names, regexp.QuoteMeta(field))
	}
	if len(names) > 0 {
		result.custom = valuePattern(strings.Join(names, "|"))
	}
	return result, nil
}

func (m masker) apply(text string) string {
	const replacement = `$1$2$3***$2$3`
	if m.credentials {
		text = privateBlock.ReplaceAllString(text, "***")
		text = cookieLine.ReplaceAllString(text, "***")
		text = jwtValue.ReplaceAllString(text, "***")
		text = awsID.ReplaceAllString(text, "***")
		text = mysqlShort.ReplaceAllString(text, `$1$2$3***$4`)
		text = secretValues.ReplaceAllString(text, replacement)
		text = authScheme.ReplaceAllString(text, `$1***`)
		text = userinfo.ReplaceAllString(text, `$1***@`)
	}
	if m.custom != nil {
		text = m.custom.ReplaceAllString(text, replacement)
	}
	if m.email {
		text = emailAddress.ReplaceAllString(text, "***")
	}
	return text
}

func loadMask(tx *sql.Tx) (masking, error) {
	var m masking
	var fields string
	err := tx.QueryRow("SELECT mask_version,mask_credentials,mask_email,mask_fields FROM archive_settings WHERE id=1").
		Scan(&m.Version, &m.Credentials, &m.Email, &fields)
	m.Fields = strings.Fields(fields)
	return m, err
}

func (s *Server) previewMask(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 128<<10)
	var input struct {
		Masking masking `json:"masking"`
		Message string  `json:"message"`
	}
	if !parse(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Message) == "" || len(input.Message) > 16384 {
		fail(w, 400, "Örnek mesaj boş olamaz ve 16 KiB sınırını aşamaz.")
		return
	}
	m, err := input.Masking.compile()
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	masked := m.apply(input.Message)
	respond(w, object{"message": masked, "changed": masked != input.Message})
}

func (s *Server) saveMask(w http.ResponseWriter, r *http.Request) {
	if s.demo {
		fail(w, 403, "Demo yalnızca önizlemeye izin verir.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	var input struct {
		Version     int64    `json:"version"`
		Credentials *bool    `json:"credentials"`
		Email       *bool    `json:"email"`
		Fields      []string `json:"fields"`
	}
	if !parse(w, r, &input) {
		return
	}
	if input.Credentials == nil || input.Email == nil || input.Fields == nil || input.Version < 1 {
		fail(w, 400, "Maskeleme ayarlarının tamamı gerekli.")
		return
	}
	m := masking{input.Version, *input.Credentials, *input.Email, input.Fields}
	if _, err := m.compile(); err != nil {
		fail(w, 400, err.Error())
		return
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if failed(w, err) {
		return
	}
	defer tx.Rollback()
	err = tx.QueryRow(`UPDATE archive_settings
 SET mask_credentials=?,mask_email=?,mask_fields=?,mask_version=mask_version+1
 WHERE id=1 AND mask_version=? RETURNING mask_version`, m.Credentials, m.Email, strings.Join(m.Fields, " "), m.Version).Scan(&m.Version)
	if err == sql.ErrNoRows {
		fail(w, 409, "Maskeleme ayarları değişti. Sayfayı yenileyin.")
		return
	}
	detail := fmt.Sprintf("Kimlik bilgileri %s · E-posta %s · %d özel alan", onOff(m.Credentials), onOff(m.Email), len(m.Fields))
	if !failed(w, err) && !failed(w, s.commitChange(tx, r, 0, "Log arşivi", detail)) {
		respond(w, m)
	}
}
