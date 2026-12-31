package provision

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// The test peer accepts one generated key on loopback. It compares the exact
// requested commands and simulates protocol replies without executing a shell.
type reply struct {
	command string
	output  string
	status  int
	prompt  int
	bundle  bool
}

func simulatePeer(t *testing.T, steps ...reply) Request {
	t.Helper()
	_, server, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(server)
	if err != nil {
		t.Fatal(err)
	}
	pub, client, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	public, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := ssh.MarshalPrivateKey(client, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
		if m.User() != "installer" || ssh.FingerprintSHA256(k) != ssh.FingerprintSHA256(public) {
			return nil, errors.New("unexpected credentials")
		}
		return nil, nil
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(8 * time.Second))
		peer, channels, requests, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			t.Error(err)
			return
		}
		defer peer.Close()
		go ssh.DiscardRequests(requests)
		for _, step := range steps {
			next, ok := <-channels
			if !ok || next.ChannelType() != "session" {
				t.Error("expected SSH session")
				return
			}
			ch, reqs, err := next.Accept()
			if err != nil {
				t.Error(err)
				return
			}
			req := <-reqs
			var command struct{ Command string }
			if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &command) != nil || command.Command != step.command {
				t.Error("command did not match immutable template")
				return
			}
			req.Reply(true, nil)
			reader := bufio.NewReader(ch)
			for i := 0; i < step.prompt; i++ {
				fmt.Fprintln(ch, "LOGSCOPE_PASSWORD_REQUIRED")
				line, _ := reader.ReadString('\n')
				if !step.bundle && (i > 0 || step.prompt == 1) {
					if line != "" {
						t.Error("sent input after rejected prompt")
					}
					ch.Close()
					return
				}
				if line != "sudo-fixture\n" {
					t.Error("unexpected sudo input")
					return
				}
			}
			io.WriteString(ch, step.output)
			if step.bundle {
				fmt.Fprintln(ch, "LOGSCOPE_READY")
				payload, err := io.ReadAll(reader)
				if err != nil || string(payload) != "test-bundle" {
					t.Error("payload did not match")
					return
				}
			}
			if step.status >= 0 {
				ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{uint32(step.status)}))
			}
			ch.Close()
		}
	}()
	t.Cleanup(func() { ln.Close(); <-done })
	return Request{Target: Target{IP: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port}, Username: "installer", Fingerprint: ssh.FingerprintSHA256(signer.PublicKey()), PrivateKey: string(pem.EncodeToMemory(raw)), SudoPassword: "sudo-fixture"}
}

func TestPreflightAndTransfer(t *testing.T) {
	for _, tc := range []struct {
		name      string
		installed bool
		arch      string
		prompt    int
		status    int
		reason    string
	}{
		{"new", false, "amd64", 1, 0, ""},
		{"maintenance", true, "arm64", 0, 0, ""},
		{"no-password", true, "arm64", 1, 0, "sudo parolası gerekli"},
		{"second-prompt", true, "amd64", 2, 0, "kabul etmedi"},
		{"unknown-after-transfer", true, "amd64", 0, -1, "Aktarımdan sonra"},
		{"certificate", false, "amd64", 0, 42, "HTTPS"},
		{"identity", true, "amd64", 0, 45, "eşleşmedi"},
		{"rollback", true, "amd64", 0, 48, "geri yüklendi"},
		{"unverified-rollback", true, "amd64", 0, 49, "dönüş doğrulanamadı"},
		{"kube-scope", true, "amd64", 0, 54, "Namespace"},
		{"kube-rbac", true, "amd64", 0, 56, "RBAC"},
		{"gpu", true, "amd64", 0, 51, "NVIDIA"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := checkHost
			openHost := OpenInstalled
			if !tc.installed {
				cmd += checkNew
				openHost = Open
			}
			req := simulatePeer(t, reply{command: cmd + checkDocker, output: tc.arch + "\n"}, reply{command: installCommand, prompt: tc.prompt, status: tc.status, bundle: tc.prompt < 2 && tc.name != "no-password"})
			req.Docker = true
			if tc.name == "no-password" {
				req.SudoPassword = ""
			}
			r, err := openHost(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			defer r.Close()
			if r.Arch != tc.arch {
				t.Fatal("wrong package selected")
			}
			err = r.Install(req.PrivilegePassword(), strings.NewReader("test-bundle"))
			if tc.reason == "" && err != nil || tc.reason != "" && (err == nil || !strings.Contains(err.Error(), tc.reason)) {
				t.Fatalf("unexpected result %v", err)
			}
			if errors.Is(err, ErrUncertain) != (tc.status < 0) {
				t.Error("incorrect credential rollback decision")
			}
		})
	}
}

func TestPreflightRefusals(t *testing.T) {
	for _, tc := range []struct {
		status int
		output string
		reason string
	}{
		{21, "", "systemd"}, {22, "", "sudo"}, {23, "", "systemd-journal"}, {24, "", "kurulu"}, {25, "", "Docker"},
		{1, "local-output", "gereksinimleri"}, {0, "ppc64le", "amd64"},
	} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			req := simulatePeer(t, reply{command: checkHost + checkNew, status: tc.status, output: tc.output})
			if r, err := Open(t.Context(), req); r != nil || err == nil || !strings.Contains(err.Error(), tc.reason) || strings.Contains(err.Error(), "local-output") {
				t.Error("preflight result", err)
			}
		})
	}
}
