package collector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"logscope/internal/model"
)

type SourceReader interface {
	Discover(context.Context) model.Inventory
	Read(context.Context, model.Watch, int64, func(model.Event) error) error
}

type Client struct {
	Build         string
	Access        string
	server, token string
	client        *http.Client
	source        SourceReader
	issues        map[string]string
}

func New(server, token string, source SourceReader) (*Client, error) {
	u, err := url.Parse(server)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("merkez adresi geçersiz")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !net.ParseIP(u.Hostname()).IsLoopback()) {
		return nil, errors.New("merkez için HTTPS kullanın. HTTP yalnızca loopback IP ile kullanılabilir")
	}
	token = strings.TrimSpace(token)
	if len(token) != 43 {
		return nil, errors.New("LOGSCOPE_TOKEN geçersiz")
	}
	httpClient := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{server: strings.TrimRight(server, "/"), token: token, client: httpClient, source: source}, nil
}
func (c *Client) post(ctx context.Context, path string, value, dest any) error {
	payload, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(payload) > 8<<20 {
		return errors.New("8 MiB paket sınırı aşıldı")
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.server+"/api/v1/agent/"+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.token)
	// An optional header keeps the inventory JSON compatible with older servers.
	if path == "sync" && c.Build != "" {
		req.Header.Set("X-Logscope-Build", c.Build)
	}
	if path == "sync" && c.Access != "" {
		req.Header.Set("X-Logscope-Access", c.Access)
	}
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("%s HTTP %d", path, res.StatusCode)
	}
	if dest != nil {
		return json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(dest)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<10))
	return err
}

// Check validates the TLS path from the target before installing any files.
// No agent credential or machine inventory is sent during this check.
func (c *Client) Check(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.server+"/healthz", nil)
	if err != nil {
		return err
	}
	res, err := c.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var health struct{ OK bool }
	if res.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&health) != nil || !health.OK {
		return errors.New("merkez sağlık kontrolü başarısız")
	}
	return nil
}
func (c *Client) collect(ctx context.Context, w model.Watch, to int64) error {
	// Flush intermediate chunks without advancing the durable cursor. Retries
	// start at the original boundary and skip already committed UIDs.
	b := model.Batch{SourceID: w.ID, From: w.From, To: to, Partial: true}
	if w.Kind == "docker" {
		b.DockerKey = w.Key
	}
	size := 0
	send := func() error {
		if err := c.post(ctx, "batch", b, nil); err != nil {
			return err
		}
		b.Events = nil
		size = 0
		return nil
	}
	err := c.source.Read(ctx, w, to, func(e model.Event) error {
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if len(b.Events) > 0 && (size+len(data) > 4<<20 || len(b.Events) >= 500) {
			if err = send(); err != nil {
				return err
			}
		}
		b.Events = append(b.Events, e)
		size += len(data)
		return nil
	})
	if err != nil {
		return err
	}
	b.Partial = false
	return send()
}
func (c *Client) Once(ctx context.Context) error {
	inventory := c.source.Discover(ctx)
	inventory.Errors = c.issues
	var watches []model.Watch
	if err := c.post(ctx, "sync", inventory, &watches); err != nil {
		return err
	}
	known := map[string]bool{}
	for _, src := range inventory.Sources {
		known[src.Kind+":"+src.Key] = true
	}
	issues := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	workers := make(chan struct{}, 4)
	until := time.Now().Add(-2 * time.Second).UnixMilli()
	for _, w := range watches {
		key := w.Kind + ":" + w.Key
		if !known[key] || until <= w.From || w.From < 1 {
			continue
		}
		select {
		case workers <- struct{}{}:
		case <-ctx.Done():
			wg.Wait()
			return ctx.Err()
		}
		wg.Go(func() {
			defer func() { <-workers }()
			job, cancel := context.WithTimeout(ctx, 40*time.Second)
			defer cancel()
			to := min(until, w.From+3600000)
			if err := c.collect(job, w, to); err != nil {
				mu.Lock()
				issues[key] = fmt.Sprintf("%.500s", err.Error())
				mu.Unlock()
				log.Printf("%s okunamadı: %v", key, err)
			}
		})
	}
	wg.Wait()
	c.issues = issues
	return nil
}
