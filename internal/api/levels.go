package api

import (
	"encoding/json"
	"regexp"
	"strings"

	"logscope/internal/logtext"
)

var (
	critical    = regexp.MustCompile(`\b(fatal|critical|kritik|crit|panic|emerg|alert|out[ _-]?of[ _-]?memory(error)?|oom[_-]?killed)\b`)
	errorText   = regexp.MustCompile(`\b(error|err|failed|failure|exception|[\w.]+exception|hata|hatası|hatasi|segfault|segmentation fault|traceback|severe|başarisiz|basarisiz)\b|\b[\w.]+error:`)
	warning     = regexp.MustCompile(`\b(warn|warning|uyari)\b`)
	klogPrefix  = regexp.MustCompile(`^([IWEF])\d{4}[ \t]`)
	logfmtLevel = regexp.MustCompile(`(?:^|\s)(?:[a-z0-9_.-]+="(?:[^"\\]|\\.)*"|(?:level|lvl|severity|levelname|log\.level)=([^ \t\r\n]+))`)
	prefixLevel = regexp.MustCompile(`^(?:\d{4}-\d\d-\d\d[t ][0-9:.,+z-]+\s+)?\[?(info|information|debug|trace|notice|warn|warning|error|err|critical|crit|panic|fatal|emerg|severe|kritik|hata|uyari|bilgi)(?:[\s:\]]|$)`)
	accessLine  = regexp.MustCompile(`(?:^|["\s])(?:get|post|put|delete|patch|head|options|connect|trace)\s+(?:(?:/\S*|\*|https?://\S+)\s+(?:http/\d+(?:\.\d+)?["']?\s+)?|\S+\s+http/\d+(?:\.\d+)?["']?\s+)(?:10[0-3]|20\d|226|30\d|([45])\d\d)[.,]?(?:[^\w.,%/-]|$)`)
)

func knownLevel(raw string) string {
	switch strings.Trim(raw, " \"'") {
	case "critical", "crit", "fatal", "emerg", "emergency", "panic", "alert", "kritik", "60":
		return "critical"
	case "error", "err", "severe", "hata", "50":
		return "error"
	case "warning", "warn", "uyari", "40":
		return "warning"
	case "info", "information", "notice", "debug", "trace", "bilgi", "10", "20", "30":
		return "info"
	}
	return ""
}
func structured(message string) string {
	var fields map[string]json.RawMessage
	if json.Unmarshal([]byte(message), &fields) != nil {
		return ""
	}
	for _, key := range []string{"level", "levelname", "severity", "log.level", "lvl", "log"} {
		value := fields[key]
		if key == "log" {
			var nested map[string]json.RawMessage
			if json.Unmarshal(value, &nested) != nil {
				continue
			}
			value = nested["level"]
		}
		if len(value) > 0 && len(value) < 64 {
			if l := knownLevel(logtext.Fold(string(value))); l != "" {
				return l
			}
		}
	}
	return ""
}

// A supplied priority or an explicit level is authoritative. Only a critical
// keyword inferred from prose is eligible for an opt-in exclusion.
func detectLevel(level, message string) (string, bool) {
	if l := knownLevel(logtext.Fold(level)); l != "" {
		return l, true
	}
	text := strings.TrimSpace(message)
	if strings.HasPrefix(text, "{") {
		if l := structured(text); l != "" {
			return l, true
		}
	}
	if m := klogPrefix.FindStringSubmatch(text); m != nil {
		return map[string]string{"I": "info", "W": "warning", "E": "error", "F": "critical"}[m[1]], true
	}
	lower := logtext.Fold(text)
	if m := prefixLevel.FindStringSubmatchIndex(lower); m != nil {
		token := lower[m[2]:m[3]]
		// A bare "Trace exporter" or "[debug endpoint]" may be prose, but right
		// after a timestamp it is the level. These ASCII tokens follow only
		// ASCII date punctuation and digits.
		dated := m[2] > 0 && lower[m[2]-1] != '['
		if token != "trace" && token != "debug" || dated || strings.HasPrefix(lower[m[3]:], ":") || strings.HasPrefix(lower[m[3]:], "]") || text[m[2]:m[3]] == strings.ToUpper(token) {
			return knownLevel(token), true
		}
	}
	if strings.Contains(lower, "=") {
		for _, match := range logfmtLevel.FindAllStringSubmatch(lower, 128) {
			if match[1] != "" {
				if l := knownLevel(match[1]); l != "" {
					return l, true
				}
			}
			if k, v, ok := strings.Cut(strings.TrimSpace(match[0]), "="); ok {
				switch k {
				case "level", "lvl", "severity", "levelname", "log.level":
					if l := knownLevel(v); l != "" {
						return l, true
					}
				}
			}
		}
	}
	// The status outranks words in the URL. An errno, an order number, a range
	// or a percentage after a path is not a status and must not hide a failure.
	if m := accessLine.FindStringSubmatch(lower); m != nil {
		switch m[1] {
		case "5":
			return "error", false
		case "4":
			return "warning", false
		default:
			return "info", false
		}
	}
	switch {
	case critical.MatchString(lower):
		return "critical", false
	case errorText.MatchString(lower):
		return "error", false
	case warning.MatchString(lower):
		return "warning", false
	}
	return "info", false
}
func classify(level, message string) string {
	value, _ := detectLevel(level, message)
	return value
}

// Preserve HTTP status codes while replacing variable IDs, timestamps and
// numbers. The normalized text is used only as a grouping key.
var variable = regexp.MustCompile(`(?i)(?:\bhttps?(?:/\d+(?:\.\d+)?)?["']?|\b(?:status(?:_?code)?|http_?status(?:_?code)?)["']?)[=:\s"']+[1-5]\d{2}\b|\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|\b0x[a-f0-9]+\b|\b[a-f0-9]{12,}\b|\d{4}-\d\d-\d\d(?:[t ]\d\d:\d\d:\d\d(?:[.,]\d+)?(?:z|[-+]\d\d:?\d\d)?)?|\d\d:\d\d:\d\d(?:[.,]\d+)?|\d+`)

func groupKey(message string) string {
	return variable.ReplaceAllStringFunc(message, func(s string) string {
		lower := strings.ToLower(s)
		if strings.HasPrefix(lower, "http") || strings.HasPrefix(lower, "status") {
			return s
		}
		return "#"
	})
}
