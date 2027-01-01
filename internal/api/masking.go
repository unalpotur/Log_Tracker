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
	secretValues = valuePattern(`(?:[\p{L}\p{N}_.-]+[_.-]pass|(?:[\p{L}\p{N}_.-]+[_.-])?(?:password|passwd|passphrase|pwd|parola|ş[iİ]fre|(?:secret|encryption|signing|app)[-_]?key|secret[-_]?key[-_]?base|pgpassword|(?:x[-_]?)?api[-_]?key|(?:(?:access|refresh|id|auth|api)[-_]?)?token|(?:client[-_]?)?secret|(?:proxy-)?authorization|private[-_]?key|access[-_]?key(?:[-_]?id)?))|(?-i:[a-zA-Z0-9_.-]+(?:Password|Passwd|Token|Secret|PrivateKey|AccessKey|ApiKey))`)
	jwtValue     = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[a-zA-Z0-9_-]+`)
	awsID        = regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)
	mysqlTool    = regexp.MustCompile(`\b(?i:mysql|mariadb)[a-zA-Z-]*\b`)
	// Attached values are always sensitive. For separated values, ignore
	// options, redirects and absolute paths and keep quoted words together.
	mysqlShort        = regexp.MustCompile(`[ \t]-p(?:[ \t]*(?:"(?:[^"\\\r\n]|\\.)*(?:"|\\?$)|'(?:[^'\\\r\n]|\\.)*(?:'|\\?$))|[^\s;|]+|[ \t]+[^\s;|&<>/-][^\s;|]*)`)
	containerName     = regexp.MustCompile(`\b(?:docker|podman)\s+(?:run|create)\b.*\s--(?:name|hostname|network-alias)(?:=|\s+)["']?$`)
	publishedPort     = regexp.MustCompile(`^(?:(?:\d{1,3}\.){3}\d{1,3}:)?\d{1,5}:\d{1,5}(?:/(?:tcp|udp|sctp))?(?:["'}\]]+)?$`)
	slackHook         = regexp.MustCompile(`(?i)(\bhttps?:\\?/\\?/hooks\.slack(?:-gov)?\.com\\?/(?:services|triggers)\\?/)[^\s"'<>|,;}\]]+`)
	credentialCommand = regexp.MustCompile(`(?:^|[\s/:"'=;&|])(?:/(?:[\w.-]+/)*)?(redis-cli|sshpass|curl)[ \t]`)
	credentialFlag    = map[string]*regexp.Regexp{
		"sshpass":   regexp.MustCompile(`^-p[ \t]*`),
		"redis-cli": regexp.MustCompile(`^(?:-a[ \t]*|--pass(?:=|[ \t]+))`),
		"curl":      regexp.MustCompile(`^(?:-[sSfLkivqIO]*u[ \t]*|--user(?:=|[ \t]+))`),
	}
	// A word can contain multiple shell-quoted parts, e.g. name:"two words".
	// Support escaped quotes in JSON command strings and truncated values.
	commandPart  = regexp.MustCompile(`^(?m:[^\s\\'";|&<>]+|\\"(?:[^\\\r\n]|\\[^"\r\n])*(?:\\"|\\?$)|\\[^\r\n]|"(?:[^"\\\r\n]|\\.)*(?:"|\\?$)|'(?:[^'\\\r\n]|\\.)*(?:'|\\?$))`)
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

// A number followed by a colon can be part of the secret. Preserve only
// complete port mappings in a container command, never in a MySQL command.
// Scan the text between flags once so skipping a mapping does not hide a
// subsequent -p from the masker.
func maskMySQL(text string) string {
	if !strings.Contains(text, "-p") || !mysqlTool.MatchString(text) {
		return text
	}
	var out strings.Builder
	var seenTool, container bool
	checked, copied := 0, 0
	for _, match := range mysqlShort.FindAllStringIndex(text, -1) {
		context := text[checked:match[0]]
		checked = match[1]
		if end := strings.LastIndexAny(context, "\r\n;|"); end >= 0 {
			context = context[end+1:]
			seenTool, container = false, false
		}
		if tool := mysqlTool.FindStringIndex(context); tool != nil {
			// "docker run --name mysql -p ..." publishes a port. In
			// "docker run mysql:8 mysql -p ..." the client owns the flag.
			container = containerName.MatchString(context[:tool[0]]) && !mysqlTool.MatchString(context[tool[1]:])
			seenTool = true
		}
		if !seenTool {
			continue
		}
		arg := text[match[0]+len(" -p") : match[1]]
		value := strings.TrimLeft(arg, " \t")
		if container && len(arg) != len(value) && publishedPort.MatchString(value) {
			continue
		}
		out.WriteString(text[copied : match[1]-len(value)])
		out.WriteString("***")
		copied = match[1]
	}
	if copied == 0 {
		return text
	}
	out.WriteString(text[copied:])
	return out.String()
}

func commandWordLen(text string, outer byte) int {
	n := 0
	for n < len(text) {
		// Retain the surrounding log field and anything after it. A quote
		// immediately after user: starts the password, even if truncated.
		if n > 0 && text[n-1] != ':' && (text[n] == '"' || text[n] == '\'') &&
			(n+1 == len(text) || strings.IndexByte(",}]", text[n+1]) >= 0 ||
				text[n] == outer && strings.IndexByte(" \t\r\n", text[n+1]) >= 0) {
			break
		}
		part := commandPart.FindString(text[n:])
		if part == "" {
			break
		}
		n += len(part)
	}
	return n
}

// The same flag can mean different things in different programs. For
// sshpass -p secret ssh -p 2222, keep the SSH port visible.
func maskCommandCredentials(text string) string {
	if !strings.Contains(text, "-") || (!strings.Contains(text, "curl") && !strings.Contains(text, "redis-cli") && !strings.Contains(text, "sshpass")) {
		return text
	}
	var out strings.Builder
	copied := 0
	for pos := 0; pos < len(text); {
		m := credentialCommand.FindStringSubmatchIndex(text[pos:])
		if m == nil {
			break
		}
		outer := text[pos+m[0]]
		tool := text[pos+m[2] : pos+m[3]]
		pos += m[3]
		for pos < len(text) && (text[pos] == ' ' || text[pos] == '\t') {
			pos = len(text) - len(strings.TrimLeft(text[pos:], " \t"))
			flag := credentialFlag[tool].FindString(text[pos:])
			pos += len(flag)
			size := commandWordLen(text[pos:], outer)
			if size == 0 {
				break
			}
			if flag == "" {
				arg := text[pos : pos+size]
				if arg == "--" || (tool == "sshpass" && !strings.HasPrefix(arg, "-")) {
					break
				}
				pos += size
				continue
			}
			out.WriteString(text[copied:pos])
			out.WriteString("***")
			pos += size
			copied = pos
			if tool == "sshpass" {
				break
			}
		}
	}
	if copied == 0 {
		return text
	}
	out.WriteString(text[copied:])
	return out.String()
}

func (m masker) apply(text string) string {
	const replacement = `$1$2$3***$2$3`
	if m.credentials {
		text = privateBlock.ReplaceAllString(text, "***")
		text = cookieLine.ReplaceAllString(text, "***")
		text = jwtValue.ReplaceAllString(text, "***")
		text = awsID.ReplaceAllString(text, "***")
		text = slackHook.ReplaceAllString(text, `$1***`)
		text = maskCommandCredentials(text)
		text = maskMySQL(text)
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
