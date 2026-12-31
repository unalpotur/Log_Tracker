package deploy

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"strings"
	"testing"
)

func TestMaintenanceBundle(t *testing.T) {
	hash := sha256.Sum256([]byte("only-registered-hash"))
	for _, action := range []string{"install", "exec", "retire", ""} {
		if _, err := Maintenance("amd64", action, "https://center", hash[:], nil, ""); err == nil {
			t.Fatal("unexpected action", action)
		}
	}
	if _, err := Maintenance("amd64", "remove", "https://center", nil, nil, ""); err == nil {
		t.Fatal("empty identity")
	}
	token := strings.Repeat("R", 43)
	for _, action := range []string{"rotate", "docker_on", "remove"} {
		key := token
		if action == "rotate" {
			key = token + "\n"
		}
		if _, err := Maintenance("amd64", action, "https://center", hash[:], nil, key); err == nil {
			t.Fatalf("unexpected replacement for %s", action)
		}
	}
	for _, action := range []string{"remove", "update", "repair", "rotate", "docker_on", "docker_off", "nvidia_on", "nvidia_off"} {
		t.Run(action, func(t *testing.T) {
			want := map[string]bool{"maintain-agent.sh": true, "expected": true}
			key := ""
			expected := fmt.Sprintf("%s\nhttps://center\n%x\n", action, hash)
			if action == "rotate" {
				key = token
				expected += token + "\n"
			}
			if action == "nvidia_on" {
				want["install-agent.sh"] = true
			}
			if action == "update" || action == "repair" {
				if !Available() {
					t.Skip("scripts/build.sh required for embedded agents")
				}
				want["logscope-agent"] = true
			}
			if action == "repair" {
				want["agent-ca.pem"] = true
				want["logscope-agent.service"] = true
			}
			for _, arch := range []string{"amd64", "arm64"} {
				b, err := Maintenance(arch, action, "https://center", hash[:], []byte("test ca"), key)
				if err != nil {
					t.Fatal(err)
				}
				reader := tar.NewReader(b)
				seen := map[string]bool{}
				for {
					h, err := reader.Next()
					if err == io.EOF {
						break
					}
					if err != nil {
						t.Fatal(err)
					}
					if seen[h.Name] || h.Mode&0077 != 0 {
						t.Fatal("duplicate or public file", h.Name)
					}
					seen[h.Name] = true
					switch h.Name {
					case "expected":
						data, err := io.ReadAll(reader)
						if err != nil || string(data) != expected {
							t.Fatal("invalid target guard")
						}
					case "logscope-agent":
						sum := sha256.New()
						if _, err := io.Copy(sum, reader); err != nil || fmt.Sprintf("%x", sum.Sum(nil)) != Build(arch) {
							t.Fatal("build mismatch", arch)
						}
					}
				}
				if !maps.Equal(want, seen) {
					t.Fatal("unexpected maintenance bundle", seen)
				}
			}
		})
	}
}
