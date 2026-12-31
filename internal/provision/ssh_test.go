package provision

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestSingleTarget(t *testing.T) {
	for _, target := range []Target{
		{IP: ""}, {IP: "example.org"}, {IP: "192.168.1.0/24"}, {IP: "192.168.1.9:22"}, {IP: "192.168.1.9\n"},
		{IP: "0.0.0.0"}, {IP: "::"}, {IP: "224.0.0.1"}, {IP: "192.168.0.2", Port: -1}, {IP: "192.168.0.2", Port: 65536},
	} {
		if _, err := target.Address(); err == nil {
			t.Errorf("unexpected target: %v", target)
		}
	}
	for target, expected := range map[Target]string{
		{IP: "10.0.2.15"}: "10.0.2.15:22", {IP: "fd12::12", Port: 2222}: "[fd12::12]:2222",
	} {
		if addr, err := target.Address(); err != nil || addr != expected {
			t.Errorf("got %q, %v", addr, err)
		}
	}
	req := Request{Target: Target{IP: "10.0.2.15"}, Username: "log_reader", Password: "only a test", Fingerprint: "SHA256:" + strings.Repeat("A", 43)}
	if err := req.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*Request){
		func(r *Request) { r.Fingerprint = "" }, func(r *Request) { r.Password = "" }, func(r *Request) { r.Username = "a b" },
		func(r *Request) { r.Password += "\n" }, func(r *Request) { r.Username = "-root" },
	} {
		copy := req
		mutate(&copy)
		if copy.Validate() == nil {
			t.Error("invalid input accepted")
		}
	}
}

// A loopback SSH server observes whether a password was sent. It never grants
// access and does not execute any commands.
func TestHostKeyVerifiedBeforeAuthentication(t *testing.T) {
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	var attempts atomic.Int32
	cfg := &ssh.ServerConfig{PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
		attempts.Add(1)
		return nil, errors.New("test rejection")
	}}
	var publicAttempts atomic.Int32
	cfg.PublicKeyCallback = func(_ ssh.ConnMetadata, _ ssh.PublicKey) (*ssh.Permissions, error) {
		publicAttempts.Add(1)
		return nil, errors.New("test rejection")
	}
	cfg.AddHostKey(signer)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 6; i++ {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			ssh.NewServerConn(conn, cfg)
			conn.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dst := Target{IP: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port}
	host, err := Identify(ctx, dst)
	if err != nil || host.Fingerprint != ssh.FingerprintSHA256(signer.PublicKey()) || attempts.Load() != 0 {
		t.Fatalf("host identity: %v %v", host, err)
	}
	req := Request{Target: dst, Username: "pilot", Password: "test-only-password", Fingerprint: "SHA256:" + strings.Repeat("B", 43)}
	if _, err = Open(ctx, req); !errors.Is(err, errMismatch) || attempts.Load() != 0 {
		t.Fatalf("key mismatch %v, %d attempts", err, attempts.Load())
	}
	if _, err = OpenInstalled(ctx, req); !errors.Is(err, errMismatch) || attempts.Load() != 0 {
		t.Fatalf("maintenance key mismatch %v, %d attempts", err, attempts.Load())
	}
	req.Fingerprint = host.Fingerprint
	if _, err = Open(ctx, req); err == nil || strings.Contains(err.Error(), req.Password) || attempts.Load() != 1 {
		t.Fatalf("authentication was not rejected safely")
	}
	_, clientKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	data, err := ssh.MarshalPrivateKey(clientKey, "logscope-test")
	if err != nil {
		t.Fatal(err)
	}
	req.PrivateKey = string(pem.EncodeToMemory(data))
	req.Password = ""
	req.SudoPassword = "for-sudo-only"
	req.Fingerprint = "SHA256:" + strings.Repeat("C", 43)
	if _, err = OpenInstalled(ctx, req); !errors.Is(err, errMismatch) || publicAttempts.Load() != 0 {
		t.Fatal("untrusted server got key authentication", err)
	}
	req.Fingerprint = host.Fingerprint
	if _, err = Open(ctx, req); err == nil || attempts.Load() != 1 || publicAttempts.Load() != 1 || strings.Contains(err.Error(), req.PrivateKey) || strings.Contains(err.Error(), req.SudoPassword) {
		t.Fatalf("wrong key authentication method: password=%d public=%d deadline=%v", attempts.Load(), publicAttempts.Load(), ctx.Err())
	}
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("test SSH server timed out")
	}
}

// Generating and opening the encrypted fixture can take multiple seconds
// with race instrumentation. Keep it out of the SSH network timeout.
func TestEncryptedKeyAndPrivilegePassword(t *testing.T) {
	_, clientKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	req := Request{Target: Target{IP: "127.0.0.1"}, Username: "pilot", Password: "password", Fingerprint: "SHA256:" + strings.Repeat("B", 43)}
	data, err := ssh.MarshalPrivateKeyWithPassphrase(clientKey, "logscope-test", []byte("for-key-only"))
	if err != nil {
		t.Fatal(err)
	}
	req.PrivateKey = string(pem.EncodeToMemory(data))
	if req.Validate() == nil {
		t.Fatal("mixed password and key accepted")
	}
	req.Password = ""
	req.Passphrase = "wrong-phrase"
	if _, err = req.authentication(); err == nil || strings.Contains(err.Error(), req.Passphrase) {
		t.Fatal("unsafe key failure")
	}
	req.Passphrase = "for-key-only"
	if req.PrivilegePassword() != "" {
		t.Fatal("key passphrase used as sudo password")
	}
	req.SudoPassword = "for-sudo-only"

	if err = req.Validate(); err != nil {
		t.Fatal(err)
	}
	if auth, err := req.authentication(); err != nil || auth == nil {
		t.Fatal("encrypted key rejected")
	}
	if req.PrivilegePassword() != "for-sudo-only" {
		t.Fatal("incorrect sudo credential")
	}
}
