package api

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var hashedFile = regexp.MustCompile(`^assets/[a-zA-Z0-9._-]+-[a-zA-Z0-9_-]{8,}\.(?:js|css|woff2|svg|png|webp)$`)

func acceptsGzip(value string) bool {
	wildcard := false
	for part := range strings.SplitSeq(value, ",") {
		coding, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		quality := 1.0
		if params != "" {
			_, q, _ := strings.Cut(strings.TrimSpace(params), "=")
			quality, _ = strconv.ParseFloat(strings.TrimSpace(q), 64)
		}
		if strings.EqualFold(coding, "gzip") {
			return quality > 0
		}
		if coding == "*" {
			wildcard = quality > 0
		}
	}
	return wildcard
}

// Only files actually present in the hashed build directory are immutable.
// Compress once on startup. HTML, API responses and misses retain no-store.
func staticHandler(ui fs.FS) http.Handler {
	type asset struct{ raw, compressed []byte }
	files := map[string]asset{}
	entries, _ := fs.ReadDir(ui, "assets")
	for _, entry := range entries {
		name := "assets/" + entry.Name()
		if entry.IsDir() || !hashedFile.MatchString(name) {
			continue
		}
		data, err := fs.ReadFile(ui, name)
		if err != nil {
			continue
		}
		item := asset{raw: data}
		switch path.Ext(name) {
		case ".js", ".css", ".svg":
			var buf bytes.Buffer
			z := gzip.NewWriter(&buf)
			if _, err = z.Write(data); err == nil && z.Close() == nil {
				item.compressed = buf.Bytes()
			}
		}
		files["/"+name] = item
	}
	fallback := http.FileServerFS(ui)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a, ok := files[r.URL.Path]
		if !ok && hashedFile.MatchString(strings.TrimPrefix(r.URL.Path, "/")) {
			fail(w, 404, "Panel dosyası bulunamadı.")
			return
		}
		if !ok || r.Method != "GET" && r.Method != "HEAD" {
			fallback.ServeHTTP(w, r)
			return
		}
		data := a.raw
		h := w.Header()
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
		h.Set("Content-Type", mime.TypeByExtension(path.Ext(r.URL.Path)))
		if a.compressed != nil {
			h.Add("Vary", "Accept-Encoding")
			if acceptsGzip(r.Header.Get("Accept-Encoding")) {
				h.Set("Content-Encoding", "gzip")
				data = a.compressed
			}
		}
		http.ServeContent(w, r, r.URL.Path, time.Time{}, bytes.NewReader(data))
	})
}
