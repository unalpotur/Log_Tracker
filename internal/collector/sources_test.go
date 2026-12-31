package collector

import (
	"logscope/internal/model"
	"strings"
	"testing"
)

func TestScan(t *testing.T) {
	for _, fixture := range []struct {
		kind, text string
		count      int
	}{
		{"service", `{"__CURSOR":"x","__REALTIME_TIMESTAMP":"1704067200100000","PRIORITY":"3","MESSAGE":"önemli"}
{"__CURSOR":"y","__REALTIME_TIMESTAMP":"1704067200200000","PRIORITY":"6","MESSAGE":[79,75]}
{"__CURSOR":"z","__REALTIME_TIMESTAMP":"1704067200300000","PRIORITY":"6","MESSAGE":"boundary"}`, 2},
		{"docker", `2024-01-01T00:00:00.010000000Z too early
2024-01-01T00:00:00.100000000Z duplicate
2024-01-01T00:00:00.100000000Z duplicate
2024-01-01T00:00:00.300000000Z too late`, 2},
	} {
		keys := map[string]bool{}
		from := int64(1704067200100)
		err := scan(strings.NewReader(fixture.text), model.Watch{Kind: fixture.kind, From: from}, from+200, func(e model.Event) error {
			keys[e.UID] = true
			if fixture.kind == "service" && e.UID == "y" && e.Message != "OK" {
				t.Error(e)
			}
			return nil
		})
		if err != nil || len(keys) != fixture.count {
			t.Fatalf("%s: %v %v", fixture.kind, keys, err)
		}
	}
}
func TestLocalOnly(t *testing.T) {
	if unitName("*.service") || unitName("unit@.service") || unitName("foo/other.service") || !unitName("a@b.service") {
		t.Fatal("bad unit validation")
	}
	for _, bad := range []string{"http://10.0.0.1", "http://localhost.invalid", "https://a:b@server", "file:///tmp/secret"} {
		if _, err := New(bad, strings.Repeat("A", 43), Local{}); err == nil {
			t.Error(bad)
		}
	}
}

func TestDockerSource(t *testing.T) {
	base := strings.Repeat("a", 64) + "\tface-engine\trepo/app:42\trunning\t"
	for _, test := range []struct {
		labels   string
		expected model.Compose
	}{
		{"\"\"\t\"\"\t\"\"", model.Compose{}},
		{"\"project\"\t\"worker\"\t\"True\"", model.Compose{Project: "project", Service: "worker", OneOff: true}},
		{"\"project\"\t\"worker\"\t\"False\"", model.Compose{Project: "project", Service: "worker"}},
	} {
		src, ok := dockerSource(base + test.labels + "\n")
		if !ok || src.Name != "face-engine" || src.State != "running" || src.Detail != "repo/app:42" {
			t.Fatal(src)
		}
		if test.expected == (model.Compose{}) && src.Compose != nil || test.expected != (model.Compose{}) && (src.Compose == nil || *src.Compose != test.expected) {
			t.Fatal(src.Compose)
		}
	}
	for _, bad := range []string{base, base + "a\tb\tc", base[1:] + "\"\"\t\"\"\t\"\""} {
		if _, ok := dockerSource(bad); ok {
			t.Fatal("accepted malformed docker list")
		}
	}
}
