package collector

import (
	"context"
	"regexp"
	"strings"

	"logscope/internal/model"
)

var frame = regexp.MustCompile(`^(?:[ \t]+(?:at\s+|File "|\.{3} \d+ more|goroutine |[^\s])|Caused by:|Suppressed:)`)

var exceptionTail = regexp.MustCompile(`^[\w.]+(?:Error|Exception):`)
var pythonTail = regexp.MustCompile(`^(?:[\w]+\.)*[A-Z][a-zA-Z0-9_]*[a-z][a-zA-Z0-9_]*(?::(?:\s|$)|$)`)
var goroutineHeader = regexp.MustCompile(`^goroutine [0-9]+ \[[^]]+\]:$`)
var goCall = regexp.MustCompile(`^(?:created by \S+|[\w./@~-]+\.(?:\([^)]*\)\.)?[\w.$\[\],*]+\()`)

// A bare Python exception name and an unindented Go function are only
// continuations inside a matching traceback. Ordinary messages stay separate.
type traceState struct {
	python, panicking, goroutine bool
}

func newTrace(line string) traceState {
	return traceState{
		python:    strings.HasPrefix(line, "Traceback (most recent call last):"),
		panicking: strings.HasPrefix(line, "panic:") || strings.HasPrefix(line, "fatal error:"),
		goroutine: goroutineHeader.MatchString(line),
	}
}

func (s *traceState) continues(line string, lines int) bool {
	if frame.MatchString(line) {
		return true
	}
	if (s.panicking || s.goroutine) && goroutineHeader.MatchString(line) {
		s.goroutine = true
		return true
	}
	if s.goroutine && goCall.MatchString(line) {
		return true
	}
	if lines > 1 && (exceptionTail.MatchString(line) || s.python && pythonTail.MatchString(line)) {
		s.python = false
		return true
	}
	return false
}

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
	var trace traceState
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
			sameOutput(pending, e) && e.Level != "critical" && trace.continues(e.Message, lines) {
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
		trace = newTrace(e.Message)
		return nil
	})
	if err != nil {
		return err
	}
	return flush()
}
