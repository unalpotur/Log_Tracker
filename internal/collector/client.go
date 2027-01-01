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
	"strconv"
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
	files         map[string]bool
	Build         string
	Access        string
	server, token string
	client        *http.Client
	source        SourceReader
	issues        map[string]string
	queue         *diskQueue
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

type responseError struct {
	reason string
	index  int
	path   string
	code   int
}

func (e responseError) Error() string {
	text := fmt.Sprintf("%s HTTP %d", e.path, e.code)
	switch e.reason {
	case "clock":
		return text + " · Ajan saati merkezden ileride. Saat eşitlemesini kontrol edin."
	case "window":
		return text + " · Geçersiz okuma aralığı veya paket boyutu."
	case "event":
		return text + fmt.Sprintf(" · Geçersiz log kaydı, sıra %d. Kimlik, zaman veya seviyeyi kontrol edin.", e.index+1)
	}
	return text
}

func transient(err error) bool {
	var status responseError
	var network *url.Error
	if errors.As(err, &status) {
		return status.code == 408 || status.code == 429 || status.code >= 500
	}
	return errors.As(err, &network) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF)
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
	if path == "sync" {
		req.Header.Set("X-Logscope-Time", strconv.FormatInt(time.Now().UnixMilli(), 10))
	}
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
		e := responseError{path: path, code: res.StatusCode, index: -1}
		// Do not echo arbitrary response bodies or proxy diagnostics to the panel.
		if path == "batch" && e.code == 400 {
			switch reason := res.Header.Get("X-Logscope-Reject"); reason {
			case "clock", "window":
				e.reason = reason
			case "event":
				if idx, parseErr := strconv.Atoi(res.Header.Get("X-Logscope-Index")); parseErr == nil && idx >= 0 && idx < 2000 {
					e.reason = reason
					e.index = idx
				}
			}
		}
		return e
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
func (c *Client) collect(ctx context.Context, w model.Watch, to int64, online bool) error {
	// Flush intermediate chunks without advancing the durable cursor. Retries
	// start at the original boundary and skip already committed UIDs.
	b := model.Batch{Since: w.Since, SourceID: w.ID, From: w.From, To: to, Partial: true}
	if w.Kind == "docker" {
		b.DockerKey = w.Key
	}
	size := 0
	var journal string
	var deliveryErr error
	send := func() error {
		if c.queue == nil {
			if err := c.post(ctx, "batch", b, nil); err != nil {
				return err
			}
		} else {
			if err := c.queue.put(b, journal); err != nil {
				return err
			}
			if online {
				if err := c.drain(ctx, w); err != nil {
					if !transient(err) && !eventRejected(err) {
						return err
					}
					// Keep sampling the rest of this window after a failed POST.
					deliveryErr, online = err, false
				}
			}
		}
		b.Events = nil
		size = 0
		return nil
	}
	reader := c.source
	var file *fileWindow
	if w.Kind == "file" {
		if !c.files[w.Key] {
			return errors.New("dosya yerel izin listesinde yok")
		}
		file = &fileWindow{SourceReader: reader}
		reader = file
	}
	err := readWindow(ctx, reader, w, to, func(e model.Event) error {
		data, err := json.Marshal(e)
		if err != nil {
			return err
		}
		if len(data) > 4<<20 && len(e.Message) > 512<<10 {
			e.Message = strings.ToValidUTF8(e.Message[:512<<10], "�") + cutMark
			data, err = json.Marshal(e)
			if err != nil {
				return err
			}
		}
		if len(b.Events) > 0 && (size+len(data) > 4<<20 || len(b.Events) >= 500) {
			if err = send(); err != nil {
				return err
			}
		}
		if w.Kind == "service" {
			journal = e.UID
		}
		b.Events = append(b.Events, e)
		size += len(data)
		return nil
	})
	if err != nil {
		return err
	}
	if file != nil {
		b.FilePosition = file.next
		journal = file.next
	}
	b.Partial = false
	if err = send(); err != nil {
		return err
	}
	return deliveryErr
}
func (c *Client) process(ctx context.Context, w model.Watch, until int64, known, online bool) error {
	var replayErr error
	if c.queue != nil {
		if online {
			if err := c.drain(ctx, w); err != nil {
				if !transient(err) {
					return err
				}
				replayErr, online = err, false
			}
		}
		// A partial tail is replayed before re-reading the same interval.
		// Otherwise every retry while offline would append the same chunks.
		pending, incomplete, err := c.queue.tail(w.ID)
		if err != nil {
			return err
		}
		if incomplete {
			return replayErr
		}
		// A capped or interrupted replay must not be bypassed by a fresh POST.
		online = online && !pending
	}
	if !known || until <= w.From || w.From < 1 {
		return replayErr
	}
	return errors.Join(replayErr, c.collect(ctx, w, min(until, w.From+3600000), online))
}

func (c *Client) Once(ctx context.Context) error {
	inventory := c.source.Discover(ctx)
	c.discoverFiles(&inventory)
	inventory.Errors = c.issues
	var watches []model.Watch
	var err error
	if c.queue != nil {
		inventory.Queue, err = c.queue.report()
		if err != nil {
			return err
		}
	}
	syncErr := c.post(ctx, "sync", inventory, &watches)
	if c.queue == nil && syncErr != nil {
		return syncErr
	}
	if c.queue != nil {
		if syncErr == nil {
			if watches == nil {
				return errors.New("merkez takip listesi eksik")
			}
			if err = c.queue.reconcile(watches); err != nil {
				return err
			}
		} else if !transient(syncErr) {
			return errors.Join(syncErr, c.queue.deny())
		}
		if syncErr != nil && inventory.Queue.Full {
			return errors.Join(syncErr, errQueueFull)
		}
		if watches, err = c.queue.cached(); err != nil {
			return errors.Join(syncErr, err)
		}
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
		if w.Kind == "docker" && strings.HasPrefix(c.Access, "false,") {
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
			if err := c.process(job, w, until, known[key], syncErr == nil); err != nil {
				var status responseError
				if c.queue != nil && errors.As(err, &status) && (status.code == 401 || status.code == 403) {
					err = errors.Join(err, c.queue.deny())
				}
				mu.Lock()
				issues[key] = fmt.Sprintf("%.500s", err.Error())
				mu.Unlock()
				log.Printf("%s okunamadı: %v", key, err)
			}
		})
	}
	wg.Wait()
	c.issues = issues
	return syncErr
}
