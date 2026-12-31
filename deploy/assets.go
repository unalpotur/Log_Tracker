package deploy

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"sync"
)

//go:embed all:assets logscope-agent.service install-agent.sh maintain-agent.sh
var files embed.FS

var builds = sync.OnceValue(func() map[string]string {
	hashes := map[string]string{}
	for _, arch := range []string{"amd64", "arm64"} {
		if data, err := files.ReadFile("assets/agent-" + arch); err == nil {
			hashes[arch] = fmt.Sprintf("%x", sha256.Sum256(data))
		}
	}
	return hashes
})

func Build(arch string) string { return builds()[arch] }

func Available() bool {
	for _, arch := range []string{"amd64", "arm64"} {
		f, err := files.Open("assets/agent-" + arch)
		if err != nil {
			return false
		}
		f.Close()
	}
	return true
}

// Bundle contains only release artifacts and the new machine's scoped token.
// SSH credentials are never part of the archive.
func Bundle(arch, server, token string, ca []byte, docker, nvidia bool) (*bytes.Reader, error) {
	return bundle(arch, server+"\n"+token+"\n", ca, docker, nvidia, "")
}

// Maintenance never transfers a replacement token or a caller-supplied
// program. The target checks its existing key before touching any files.
func Maintenance(arch, action, server string, tokenHash, ca []byte) (*bytes.Reader, error) {
	if len(tokenHash) != sha256.Size || (action != "update" && action != "repair" && action != "remove") {
		return nil, errors.New("geçersiz bakım paketi")
	}
	if action != "repair" {
		ca = nil
	}
	return bundle(arch, fmt.Sprintf("%s\n%s\n%x\n", action, server, tokenHash), ca, false, false, action)
}

func bundle(arch, input string, ca []byte, docker, nvidia bool, action string) (*bytes.Reader, error) {
	if arch != "amd64" && arch != "arm64" {
		return nil, errors.New("desteklenmeyen mimari")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	add := func(name string, b []byte, mode int64) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: mode, Size: int64(len(b))}); err != nil {
			return err
		}
		_, err := tw.Write(b)
		return err
	}
	paths := []string{"install-agent.sh"}
	inputFile := "input"
	if action != "" {
		paths = []string{"maintain-agent.sh"}
		inputFile = "expected"
	}
	if action != "remove" {
		paths = append(paths, "assets/agent-"+arch)
	}
	if action == "" || action == "repair" {
		paths = append(paths, "logscope-agent.service")
	}
	for _, path := range paths {
		data, err := files.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if path == "assets/agent-"+arch {
			path = "logscope-agent"
		}
		if err := add(path, data, 0700); err != nil {
			return nil, err
		}
	}
	if len(ca) > 0 {
		if err := add("agent-ca.pem", ca, 0600); err != nil {
			return nil, err
		}
	}
	if docker {
		if err := add("docker", nil, 0600); err != nil {
			return nil, err
		}
	}
	if nvidia {
		if err := add("nvidia", nil, 0600); err != nil {
			return nil, err
		}
	}
	if err := add(inputFile, []byte(input), 0600); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return bytes.NewReader(buf.Bytes()), nil
}
