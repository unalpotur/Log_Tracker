//go:build linux

package deploy

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestModelLauncher(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "test.sock")
	// Exercise the launcher without loading weights or starting another service.
	t.Setenv("LOGSCOPE_AI_BIN", "/bin/true")
	launch := func(want bool) {
		t.Helper()
		out, err := exec.Command("bash", "run-ai.sh", "run-ai.sh", socket).CombinedOutput()
		if (err == nil) != want {
			t.Fatalf("launch success wanted %v: %v %s", want, err, out)
		}
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	launch(false)
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	launch(true)
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	l.SetUnlinkOnClose(false)
	defer l.Close()
	launch(false)
	if _, err := os.Lstat(socket); err != nil {
		t.Fatal("live socket lost", err)
	}
	l.Close()
	launch(true)
	if _, err := os.Lstat(socket); !os.IsNotExist(err) {
		t.Fatal("stale socket not removed", err)
	}
	if err := os.WriteFile(socket, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	launch(false)
	if b, err := os.ReadFile(socket); err != nil || string(b) != "keep" {
		t.Fatal("file modified", err)
	}
}
