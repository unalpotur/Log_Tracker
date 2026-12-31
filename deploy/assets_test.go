package deploy

import (
	"archive/tar"
	"io"
	"testing"
)

func TestBundleDeviceAccess(t *testing.T) {
	if !Available() {
		t.Skip("run scripts/build.sh first to embed agent binaries")
	}
	for _, docker := range []bool{true, false} {
		for _, nvidia := range []bool{false, true} {
			bundle, err := Bundle("amd64", "https://example.org", "test", nil, docker, nvidia)
			if err != nil {
				t.Fatal(err)
			}
			r := tar.NewReader(bundle)
			files := map[string]bool{}
			for {
				header, err := r.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				files[header.Name] = true
			}
			if files["docker"] != docker || files["nvidia"] != nvidia || !files["install-agent.sh"] {
				t.Fatal("unexpected permissions", files)
			}
		}
	}
}
