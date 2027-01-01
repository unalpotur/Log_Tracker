package collector

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"logscope/internal/model"
)

type linesFixture []model.Event

func (linesFixture) Discover(context.Context) model.Inventory { return model.Inventory{} }
func (lines linesFixture) Read(_ context.Context, _ model.Watch, _ int64, emit func(model.Event) error) error {
	for _, e := range lines {
		if err := emit(e); err != nil {
			return err
		}
	}
	return nil
}
func TestJoinFramesWithinSource(t *testing.T) {
	lines := linesFixture{
		{At: 10, UID: "a", Message: "Traceback (most recent call last):"},
		{At: 12, UID: "b", Message: "  File path"},
		{At: 14, UID: "c", Message: "ValueError: empty"},
		{At: 16, UID: "d", Message: "ERROR separate"},
		{At: 5000, UID: "e", Message: "  new error"},
		{At: 5001, UID: "f", Message: "  critical", Level: "critical"},
	}
	w := model.Watch{ID: 1, Kind: "service", Key: "app.service", Since: 1, From: 1, Multiline: true}
	var got []model.Event
	if err := readWindow(t.Context(), lines, w, 9999, func(e model.Event) error { got = append(got, e); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got[0].UID != "c" || got[0].At != 10 || !strings.Contains(got[0].Message, "\nValueError") {
		t.Fatal(got)
	}
	k := &model.KubeOrigin{PodUID: "p", Container: "server"}
	if sameOutput(model.Event{Kube: k, UID: "k8s:p:server:1:hash:0"}, model.Event{Kube: k, UID: "k8s:p:server:2:other:0"}) {
		t.Fatal("crossed generations")
	}
	c := queueClient(t, "https://center", "a")
	if err := c.EnableQueue(filepath.Join(t.TempDir(), "spool"), 8<<20); err != nil {
		t.Fatal(err)
	}
	for _, value := range []bool{true, false} {
		w.Multiline = value
		if err := c.queue.reconcile([]model.Watch{w}); err != nil {
			t.Fatal(err)
		}
		if ws, err := c.queue.cached(); err != nil || len(ws) != 1 || ws[0].Multiline != value {
			t.Fatal(ws, err)
		}
	}
}

func TestTraceBoundaries(t *testing.T) {
	for _, trace := range [][]string{
		{"Traceback (most recent call last):", "  File \"run.py\", line 10", "KeyboardInterrupt"},
		{"Traceback (most recent call last):", "  File \"run.py\", line 10", "custom.CannotConnect: unreachable"},
		{"panic: queue blocked", "goroutine 15 [running]:", "main.(*worker).Run(0xc000)", "\t/src/main.go:20 +0x34", "created by main.main in goroutine 1", "\t/src/main.go:21 +0x20"},
		{"fatal error: deadlock", "goroutine 1 [chan receive]:", "main.main()", "\t/src/main.go:1"},
	} {
		var input linesFixture
		for i, msg := range append(trace, "INFO: next", "main.run()") {
			input = append(input, model.Event{At: int64(i + 1), UID: "u", Message: msg})
		}
		var result []string
		if err := readWindow(t.Context(), input, model.Watch{Kind: "service", Multiline: true}, 100, func(e model.Event) error { result = append(result, e.Message); return nil }); err != nil {
			t.Fatal(err)
		}
		if len(result) != 3 || result[0] != strings.Join(trace, "\n") {
			t.Fatalf("%q", result)
		}
	}
}
