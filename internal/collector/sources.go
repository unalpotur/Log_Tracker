package collector

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"logscope/internal/model"
)

const dockerSocket = "--host=unix:///var/run/docker.sock"

// Only request the identity labels. JSON quoting keeps tabs and newlines
// in label values out of the row framing.
const dockerFormat = "{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t" +
	`{{json (.Label "com.docker.compose.project")}}` + "\t" +
	`{{json (.Label "com.docker.compose.service")}}` + "\t" +
	`{{json (.Label "com.docker.compose.oneoff")}}`

func dockerSource(line string) (model.Source, bool) {
	f := strings.Split(strings.TrimSuffix(line, "\n"), "\t")
	if len(f) != 7 || !dockerID.MatchString(f[0]) || f[1] == "" {
		return model.Source{}, false
	}
	src := model.Source{Kind: "docker", Key: f[0], Name: f[1], Detail: f[2], State: f[3]}
	var labels [3]string
	for i := range labels {
		if json.Unmarshal([]byte(f[i+4]), &labels[i]) != nil {
			return model.Source{}, false
		}
	}
	if (labels[0] != "" && labels[1] != "") || strings.EqualFold(labels[2], "true") {
		src.Compose = &model.Compose{Project: labels[0], Service: labels[1], OneOff: strings.EqualFold(labels[2], "true")}
		if !src.Compose.Valid() {
			return model.Source{}, false
		}
	}
	return src, true
}

var dockerID = regexp.MustCompile("^[0-9a-f]{64}$")

type Local struct {
	User     bool
	NoDocker bool
}

func output(ctx context.Context, program string, args ...string) (string, error) {
	sub, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(sub, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "SYSTEMD_COLORS=0")
	out, err := cmd.Output()
	if err != nil {
		if ex, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("%s: %.250s", program, strings.TrimSpace(string(ex.Stderr)))
		}
		return "", err
	}
	return string(out), nil
}
func localIP() string {
	addrs, _ := net.InterfaceAddrs()
	for _, item := range addrs {
		if n, ok := item.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
			return n.IP.String()
		}
	}
	return ""
}
func unitName(name string) bool {
	return strings.HasSuffix(name, ".service") && !strings.ContainsAny(name, "*/?[]\t\r\n ") && !strings.HasSuffix(name, "@.service")
}

func (l Local) Discover(ctx context.Context) model.Inventory {
	host, _ := os.Hostname()
	result := model.Inventory{Host: host, IP: localIP(), Sources: []model.Source{}}
	var issues []string
	units := map[string]model.Source{}
	for _, task := range []string{"list-unit-files", "list-units"} {
		args := []string{task, "--type=service", "--all", "--no-pager", "--no-legend", "--plain", "--full"}
		if l.User {
			args = append(args, "--user")
		}
		out, err := output(ctx, "systemctl", args...)
		if err != nil {
			issues = append(issues, err.Error())
			continue
		}
		for line := range strings.Lines(out) {
			f := strings.Fields(line)
			if len(f) < 2 || !unitName(f[0]) {
				continue
			}
			unit := model.Source{Kind: "service", Key: f[0], Name: f[0], Detail: f[1], State: "inactive"}
			if task == "list-units" {
				if len(f) < 4 || f[1] == "not-found" {
					continue
				}
				unit.State = f[3]
				unit.Detail = strings.Join(f[4:], " ")
				if f[2] == "failed" {
					unit.State = "failed"
				}
			}
			units[f[0]] = unit
		}
	}
	for _, u := range units {
		result.Sources = append(result.Sources, u)
	}
	if !l.NoDocker {
		out, err := output(ctx, "docker", dockerSocket, "ps", "--all", "--no-trunc", "--format", dockerFormat)
		if err != nil {
			issues = append(issues, model.DockerInventoryIssue+" "+err.Error())
		} else {
			incomplete := false
			for line := range strings.Lines(out) {
				src, ok := dockerSource(line)
				if !ok {
					incomplete = true
					continue
				}
				result.Sources = append(result.Sources, src)
			}
			if incomplete {
				issues = append(issues, model.DockerInventoryIssue+" Geçersiz konteyner satırı.")
			}
		}
	}
	result.Issue = strings.Join(issues, " · ")
	return result
}

func journalEvent(line []byte) (model.Event, error) {
	var record struct {
		Cursor   string          `json:"__CURSOR"`
		Stamp    string          `json:"__REALTIME_TIMESTAMP"`
		Priority string          `json:"PRIORITY"`
		Message  json.RawMessage `json:"MESSAGE"`
	}
	if err := json.Unmarshal(line, &record); err != nil {
		return model.Event{}, err
	}
	us, err := strconv.ParseInt(record.Stamp, 10, 64)
	if err != nil || record.Cursor == "" {
		return model.Event{}, errors.New("journald konumu veya zamanı eksik")
	}
	var msg string
	if err = json.Unmarshal(record.Message, &msg); err != nil {
		var b []byte
		if json.Unmarshal(record.Message, &b) == nil {
			msg = string(b)
		} else {
			msg = string(record.Message)
		}
	}
	level := map[string]string{"0": "critical", "1": "critical", "2": "critical", "3": "error", "4": "warning"}[record.Priority]
	return model.Event{UID: record.Cursor, At: us / 1000, Message: msg, Level: level}, nil
}
func dockerEvent(line []byte, ordinal int) (model.Event, error) {
	stamp, message, ok := bytes.Cut(line, []byte(" "))
	if !ok {
		return model.Event{}, errors.New("Docker log zaman damgası alınamadı")
	}
	t, err := time.Parse(time.RFC3339Nano, string(stamp))
	if err != nil {
		return model.Event{}, errors.New("Docker log akışı okunamadı. Soket yetkisini ve log sürücüsünü kontrol edin.")
	}
	uid := fmt.Sprintf("%d:%x:%d", t.UnixNano(), sha256.Sum256(message), ordinal)
	return model.Event{UID: uid, At: t.UnixMilli(), Message: string(message)}, nil
}

// Read only an exact identifier confirmed in the current local inventory.
// Linux applications often emit ERROR on stdout at journal priority 6.
func (l Local) Read(ctx context.Context, w model.Watch, to int64, emit func(model.Event) error) error {
	err := l.read(ctx, w, to, emit)
	if errors.Is(err, errCursorGone) && ctx.Err() == nil {
		// A vacuumed cursor may seek to the nearest remaining record.
		// Retry by time only before emitting the first new event.
		w.JournalCursor = ""
		return l.read(ctx, w, to, emit)
	}
	return err
}

var errCursorGone = errors.New("journald imleci artık bulunamıyor")

func (l Local) read(ctx context.Context, w model.Watch, to int64, emit func(model.Event) error) error {
	sub, cancel := context.WithCancel(ctx)
	defer cancel()
	var cmd *exec.Cmd
	switch {
	case w.Kind == "service" && unitName(w.Key):
		flag := "--unit="
		if l.User {
			flag = "--user-unit="
		}
		stamp := func(ms int64) string { return fmt.Sprintf("@%d.%03d", ms/1000, ms%1000) }
		from := "--since=" + stamp(w.From)
		if w.JournalCursor != "" {
			from = "--cursor=" + w.JournalCursor
		}
		cmd = exec.CommandContext(sub, "journalctl", flag+w.Key, from, "--until="+stamp(to), "--output=json", "--output-fields=MESSAGE,PRIORITY", "--all", "--quiet", "--no-pager")
	case w.Kind == "docker" && !l.NoDocker && dockerID.MatchString(w.Key):
		stamp := func(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339Nano) }
		cmd = exec.CommandContext(sub, "docker", dockerSocket, "logs", "--timestamps", "--since="+stamp(w.From), "--until="+stamp(to), w.Key)
	default:
		return errors.New("yerel kaynak tanımlayıcısı geçersiz")
	}
	cmd.Env = append(os.Environ(), "LC_ALL=C.UTF-8", "SYSTEMD_COLORS=0")
	output, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var diagnostics bytes.Buffer
	if w.Kind == "docker" {
		cmd.Stderr = cmd.Stdout
	} else {
		cmd.Stderr = &diagnostics
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	err = scan(output, w, to, emit)
	if err != nil {
		cancel()
		_ = output.Close()
	}
	runErr := cmd.Wait()
	if err != nil {
		return err
	}
	if runErr != nil {
		return fmt.Errorf("%v %.300s", runErr, diagnostics.String())
	}
	return nil
}
func scan(input io.Reader, w model.Watch, to int64, emit func(model.Event) error) error {
	reader := newLogLines(input, w.Kind == "service")
	var prev int64
	counts := map[[32]byte]int{}
	verifyCursor := w.Kind == "service" && w.JournalCursor != ""
	for reader.Scan() {
		var e model.Event
		var err error
		if w.Kind == "service" {
			e, err = journalEvent(reader.Bytes())
			if verifyCursor {
				if err != nil || e.UID != w.JournalCursor {
					return errCursorGone
				}
				verifyCursor = false
				continue
			}
		} else {
			line := reader.Bytes()
			e, err = dockerEvent(line, 0)
			if err == nil {
				if prev != e.At {
					clear(counts)
					prev = e.At
				}
				fp := sha256.Sum256(append(line, reader.suffix...))
				if counts[fp] > 0 {
					e, err = dockerEvent(line, counts[fp])
				}
				counts[fp]++
				e.UID += reader.suffix
			}
		}
		if err != nil {
			return err
		}
		if e.At < w.From || e.At >= to {
			continue
		}
		if !utf8.ValidString(e.Message) {
			e.Message = strings.ToValidUTF8(e.Message, "�")
		}
		if err = emit(e); err != nil {
			return err
		}
	}
	if verifyCursor && reader.Err() == nil {
		return errCursorGone
	}
	return reader.Err()
}
