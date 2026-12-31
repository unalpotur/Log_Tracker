package deploy

import (
	"archive/tar"
	"crypto/sha256"
	"fmt"
	"io"
	"maps"
	"testing"
)

func TestMaintenanceBundle(t *testing.T) {
	hash := sha256.Sum256([]byte("only-registered-hash"))
	for _, action := range []string{"install", "exec", "retire", ""} {
		if _, err := Maintenance("amd64", action, "https://center", hash[:], nil); err == nil {
			t.Fatal("unexpected action", action)
		}
	}
	if _, err := Maintenance("amd64", "remove", "https://center", nil, nil); err == nil {
		t.Fatal("empty identity")
	}
	for _, action := range []string{"remove", "update", "repair"} {
		t.Run(action, func(t *testing.T) {
			want := map[string]bool{"maintain-agent.sh": true, "expected": true}
			if action != "remove" {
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
				b, err := Maintenance(arch, action, "https://center", hash[:], []byte("test ca"))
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
						if err != nil || string(data) != fmt.Sprintf("%s\nhttps://center\n%x\n", action, hash) {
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
