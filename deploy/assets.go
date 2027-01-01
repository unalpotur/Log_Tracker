package deploy

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"sync"
)

//go:embed all:assets logscope-agent.service install-agent.sh maintain-agent.sh verify-agent.sh kubernetes-access.py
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

var tokenFormat = regexp.MustCompile(`^[a-zA-Z0-9_-]{43}$`)

// Only a rotation may carry a new token. The remote script checks its
// existing key and the configured center before touching any managed path.
func Maintenance(arch, action, server string, tokenHash, ca []byte, replacement string) (*bytes.Reader, error) {
	if len(tokenHash) != sha256.Size {
		return nil, errors.New("geçersiz bakım paketi")
	}
	input := fmt.Sprintf("%s\n%s\n%x\n", action, server, tokenHash)
	switch action {
	case "rotate":
		if !tokenFormat.MatchString(replacement) {
			return nil, errors.New("geçersiz ajan anahtarı")
		}
		input += replacement + "\n"
	case "update", "repair", "remove", "docker_on", "docker_off", "nvidia_on", "nvidia_off":
		if replacement != "" {
			return nil, errors.New("beklenmeyen ajan anahtarı")
		}
	default:
		return nil, errors.New("geçersiz bakım işlemi")
	}
	if action != "repair" {
		ca = nil
	}
	return bundle(arch, input, ca, false, false, action)
}

// Only a namespace can cross the SSH boundary. The cluster identity is
// derived from the center's stable agent id. Neither a kubeconfig nor an API
// address is accepted from the panel.
var namespacePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func ValidNamespace(ns string) bool { return namespacePattern.MatchString(ns) }

func KubernetesMaintenance(arch, action, server string, tokenHash []byte, agent int64, namespace string) (*bytes.Reader, error) {
	if (action != "kube_on" && action != "kube_off") || agent < 1 || len(tokenHash) != sha256.Size || !ValidNamespace(namespace) || Build(arch) == "" {
		return nil, errors.New("geçersiz Kubernetes bakım paketi")
	}
	input := fmt.Sprintf("%s\n%s\n%x\nkube-%d\n%s\n%s\n", action, server, tokenHash, agent, namespace, Build(arch))
	return bundle(arch, input, nil, false, false, action)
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
	if action == "kube_on" || action == "kube_off" {
		paths = append(paths, "kubernetes-access.py")
	}
	if action == "nvidia_on" {
		// Reuse exactly the installation-time device allowlist generator.
		paths = append(paths, "install-agent.sh")
	}
	if action == "" || action == "update" || action == "repair" {
		paths = append(paths, "assets/agent-"+arch, "verify-agent.sh")
		sig, err := files.ReadFile("assets/agent-" + arch + ".sig")
		if err == nil {
			if len(sig) != 64 {
				return nil, errors.New("geçersiz ajan imzası")
			}
			if err := add("logscope-agent.sig", sig, 0600); err != nil {
				return nil, err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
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
