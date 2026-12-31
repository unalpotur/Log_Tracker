package collector

import (
	"context"
	"regexp"
	"strings"

	"logscope/internal/model"
)

var frame = regexp.MustCompile(`^(?:[ \t]+(?:at\s+|File "|\.{3} \d+ more|goroutine |[^\s])|Caused by:|Suppressed:)`)

var exceptionTail = regexp.MustCompile(`^[\w.]+(?:Error|Exception):`)

func sameOutput(a, b model.Event) bool {
	if a.Kube == nil || b.Kube == nil {
		return a.Kube == nil && b.Kube == nil
	}
	if a.Kube.Event || b.Kube.Event || *a.Kube != *b.Kube {
		return false
	}
	// Never join the last line of a previous container to its replacement.
	generation := func(uid string) string {
		if i := strings.LastIndexByte(uid, ':'); i > 0 {
			if j := strings.LastIndexByte(uid[:i], ':'); j > 0 {
				return uid[:j]
			}
		}
		return uid
	}
	return generation(a.UID) == generation(b.UID)
}

// Join only adjacent frames in one collection window. Flush before switching
// pods, crossing time gaps or exceeding the bounded group size.
func readWindow(ctx context.Context, source SourceReader, w model.Watch, to int64, emit func(model.Event) error) error {
	if !w.Multiline {
		return source.Read(ctx, w, to, emit)
	}
	var pending model.Event
	var buf strings.Builder
	var last int64
	lines := 0
	flush := func() error {
		if lines == 0 {
			return nil
		}
		if lines > 1 {
			pending.Message = buf.String()
			buf.Reset()
		}
		lines = 0
		return emit(pending)
	}
	err := source.Read(ctx, w, to, func(e model.Event) error {
		if lines > 0 && lines < 128 && e.At >= last && e.At-last <= 2000 && len(pending.Message)+buf.Len()+len(e.Message)+1 <= 512<<10 &&
			sameOutput(pending, e) && (frame.MatchString(e.Message) || lines > 1 && exceptionTail.MatchString(e.Message)) && e.Level != "critical" {
			if lines == 1 {
				buf.WriteString(pending.Message)
				pending.Message = ""
			}
			buf.WriteByte('\n')
			buf.WriteString(e.Message)
			if w.Kind == "service" {
				pending.UID = e.UID
			}
			if e.Level == "error" && pending.Level != "critical" {
				pending.Level = "error"
			}
			lines++
			last = e.At
			return nil
		}
		if err := flush(); err != nil {
			return err
		}
		pending, last, lines = e, e.At, 1
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}
