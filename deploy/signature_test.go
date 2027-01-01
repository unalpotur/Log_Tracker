package deploy

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestAgentSignature(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("OpenSSL required for signature tests")
	}
	dir := t.TempDir()
	verifier, err := files.ReadFile("verify-agent.sh")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want int) {
		t.Helper()
		cmd := exec.Command("/bin/bash", "./verify-agent.sh", "trusted.pub")
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("expected %d: %v %s", want, err, out)
		}
	}
	write("verify-agent.sh", verifier)
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatal(err)
	}
	key := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})
	payload := []byte("linux-agent-test")
	write("logscope-agent", payload)
	write("trusted.pub", key)
	check(58) // no signature
	write("logscope-agent.sig", ed25519.Sign(private, payload))
	check(0)
	write("logscope-agent", []byte("unexpected"))
	check(58)
	write("logscope-agent", payload)
	if err := os.Chmod(filepath.Join(dir, "trusted.pub"), 0660); err != nil {
		t.Fatal(err)
	}
	check(58)
	if err := os.Chmod(filepath.Join(dir, "trusted.pub"), 0600); err != nil {
		t.Fatal(err)
	}
	_, other, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	write("logscope-agent.sig", ed25519.Sign(other, payload))
	check(58)
	write("logscope-agent.sig", []byte("truncated"))
	check(58)
	write("logscope-agent.sig", ed25519.Sign(private, payload))
	path := filepath.Join(dir, "trusted.pub")
	if err := os.Rename(path, path+".bak"); err != nil {
		t.Fatal(err)
	}
	check(58)
	if err := os.Symlink(path+".bak", path); err != nil {
		t.Fatal(err)
	}
	check(58)
}
