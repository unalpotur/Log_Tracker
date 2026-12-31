package deploy

import (
	"archive/tar"
	"bytes"
	"embed"
	"errors"
	"fmt"
)

//go:embed all:assets logscope-agent.service install-agent.sh
var files embed.FS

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
	for _, path := range []string{"assets/agent-" + arch, "logscope-agent.service", "install-agent.sh"} {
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
	if err := add("input", []byte(fmt.Sprintf("%s\n%s\n", server, token)), 0600); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	return bytes.NewReader(buf.Bytes()), nil
}
