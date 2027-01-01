package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/smtp"
	"slices"
	"strconv"
	"strings"
	"time"
)

type RetryAfter struct{ Seconds int64 }

func (e RetryAfter) Error() string {
	return fmt.Sprintf("Telegram hız sınırı. %d saniye sonra yeniden denenecek.", e.Seconds)
}

type DiskStatus struct {
	Mount   string `json:"mount"`
	Percent int    `json:"percent"`
}
type Event struct {
	Disk     *DiskStatus `json:"disk,omitempty"`
	Sources  []string    `json:"-"`
	Summary  int         `json:"-"`
	Critical int         `json:"-"`
	ID       int64       `json:"deliveryId"`
	Event    string      `json:"event"`
	Created  int64       `json:"created"`
	Alarm    int64       `json:"alarmId,omitempty"`
	Agent    string      `json:"agent,omitempty"`
	Source   string      `json:"source,omitempty"`
	Category string      `json:"category,omitempty"`
	Level    string      `json:"level,omitempty"`
	Count    int         `json:"count,omitempty"`
	Link     string      `json:"link,omitempty"`
}

// Add only the names already allowed for this notification target.
func (e *Event) AddSource(agent, source string) {
	if len(e.Sources) >= 3 {
		return
	}
	name := strings.Join(strings.Fields(agent), " ")
	if source != "" {
		name += " / " + strings.Join(strings.Fields(source), " ")
	}
	if runes := []rune(name); len(runes) > 96 {
		name = string(runes[:95]) + "…"
	}
	if name != "" && !slices.Contains(e.Sources, name) {
		e.Sources = append(e.Sources, name)
	}
}

func (e Event) text() (string, string) {
	if e.Summary > 1 {
		body := fmt.Sprintf("%d yeni alarm, %d kritik.", e.Summary, e.Critical)
		for _, name := range e.Sources {
			body += "\n• " + name
		}
		if e.Link != "" {
			body += "\n" + e.Link
		}
		return "Logscope · Alarm özeti", body
	}
	title := "Logscope · " + map[string]string{"test": "Deneme bildirimi", "opened": "Alarm açıldı", "reminder": "Alarm tekrarladı", "resolved": "Alarm kapatıldı", "recovered": "Hata tekrarlanmadı"}[e.Event]
	if e.Event == "test" {
		return title, "Bu bir Logscope bağlantı testidir."
	}
	clean := func(v string) string { return strings.Join(strings.Fields(v), " ") }
	if headings, ok := map[string][2]string{
		"disk_full":      {"Disk doluluğu", "Disk doluluğu normale döndü"},
		"gpu_driver":     {"NVIDIA sürüm uyuşmazlığı", "GPU ölçümü normale döndü"},
		"agent_offline":  {"Ajan çevrimdışı", "Ajan yeniden çevrimiçi"},
		"service_down":   {"Servis çalışmıyor", "Servis yeniden çalışıyor"},
		"kubernetes":     {"Kubernetes kaynağında sorun var", "Kubernetes kaynağı düzeldi"},
		"container_down": {"Docker konteyneri çalışmıyor", "Docker konteyneri yeniden çalışıyor"},
	}[e.Category]; ok {
		title = "Logscope · " + headings[0]
		if e.Event == "recovered" {
			title = "Logscope · " + headings[1]
		}
		name := clean(e.Agent)
		if e.Category == "disk_full" && e.Disk != nil {
			name += fmt.Sprintf(" · %s · %%%d", clean(e.Disk.Mount), e.Disk.Percent)
		}
		if e.Source != "" {
			name += " / " + clean(e.Source)
		}
		return title, fmt.Sprintf("Alarm #%d · %s\n%s\n%s", e.Alarm, name, time.UnixMilli(e.Created).UTC().Format(time.RFC3339), e.Link)
	}
	level := map[string]string{"critical": "Kritik", "error": "Hata", "custom": "Kural"}[e.Level]
	return title, fmt.Sprintf("Alarm #%d · %s\n%s / %s\n%d kayıt · %s\n%s", e.Alarm, level, clean(e.Agent), clean(e.Source), e.Count, time.UnixMilli(e.Created).UTC().Format(time.RFC3339), e.Link)
}

type Sender struct {
	dial func(context.Context, string, string) (net.Conn, error)
	tls  *tls.Config
}

// Resolve once and dial the checked IP, retaining the original hostname for
// certificate validation. Private relays require a server-side host exception.
func NewSender(privateHosts string) *Sender {
	allowed := map[string]bool{}
	for _, s := range strings.Split(privateHosts, ",") {
		if key := strings.ToLower(strings.TrimSpace(s)); key != "" {
			allowed[key] = true
		}
	}
	return &Sender{dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
		h, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", h)
		if err != nil {
			return nil, err
		}
		d := net.Dialer{Timeout: 5 * time.Second}
		for _, ip := range ips {
			ip = ip.Unmap()
			if !public(ip) && !(allowed[strings.ToLower(h)] && ip.IsPrivate()) {
				continue
			}
			conn, err := d.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, errors.New("Bildirim hedefi erişilebilir değil.")
	}, tls: &tls.Config{MinVersion: tls.VersionTLS12}}
}

var reserved = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("::/96"),
}

func public(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range reserved {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// Never return provider-controlled messages, SMTP transcripts or URLs to logs
// or the browser. Some providers embed tokens directly in the request URL.
func (s *Sender) Send(ctx context.Context, kind string, c Config, e Event) error {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	title, body := e.text()
	if kind == "email" {
		if err := s.email(ctx, c, e.ID, title, body); err != nil {
			return errors.New("SMTP gönderimi başarısız. Erişim, TLS ve hesap ayarlarını kontrol edin.")
		}
		return nil
	}
	url := c.URL
	var data any = e
	if kind == "telegram" {
		url = "https://api.telegram.org/bot" + c.Token + "/sendMessage"
		data = map[string]any{"chat_id": c.Chat, "text": title + "\n" + body, "link_preview_options": map[string]bool{"is_disabled": true}}
	} else if kind != "webhook" {
		return errors.New("Geçersiz kanal.")
	}
	payload, err := json.Marshal(data)
	if err != nil {
		return errors.New("Bildirim hazırlanamadı.")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return errors.New("Hedef adres geçersiz.")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", fmt.Sprintf("logscope-%d", e.ID))
	if kind == "webhook" && c.SigningKey != "" {
		stamp := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(c.SigningKey))
		mac.Write([]byte(stamp + "."))
		mac.Write(payload)
		req.Header.Set("X-Logscope-Timestamp", stamp)
		req.Header.Set("X-Logscope-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
	}
	transport := &http.Transport{DialContext: s.dial, TLSClientConfig: s.tls, DisableKeepAlives: true}
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("HTTPS bağlantısı kurulamadı. Hedef adresini, ağ iznini ve sertifikayı kontrol edin.")
	}
	defer resp.Body.Close()
	if kind == "telegram" && resp.StatusCode == http.StatusTooManyRequests {
		var info struct {
			Parameters struct {
				Retry int64 `json:"retry_after"`
			} `json:"parameters"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&info)
		seconds := info.Parameters.Retry
		if seconds <= 0 {
			seconds, _ = strconv.ParseInt(resp.Header.Get("Retry-After"), 10, 64)
		}
		if seconds <= 0 {
			seconds = 30
		}
		return RetryAfter{Seconds: min(seconds, 86400)}
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Hedef HTTP %d yanıtı verdi.", resp.StatusCode)
	}
	if kind == "telegram" {
		var result struct {
			OK bool `json:"ok"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&result) != nil || !result.OK {
			return errors.New("Telegram gönderimi doğrulamadı. Bot ve sohbet izinlerini kontrol edin.")
		}
	}
	return nil
}

func (s *Sender) email(ctx context.Context, c Config, id int64, title, body string) error {
	conn, err := s.dial(ctx, "tcp", net.JoinHostPort(c.Host, strconv.Itoa(c.Port)))
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	cfg := s.tls.Clone()
	cfg.ServerName = c.Host
	var socket net.Conn = conn
	if c.Mode == "tls" {
		socket = tls.Client(conn, cfg)
	} else if c.Mode != "starttls" {
		return errors.New("TLS gerekli")
	}
	client, err := smtp.NewClient(socket, c.Host)
	if err != nil {
		return err
	}
	defer client.Close()
	if c.Mode == "starttls" {
		if err = client.StartTLS(cfg); err != nil {
			return err
		}
	}
	if c.Username != "" {
		if err = client.Auth(smtp.PlainAuth("", c.Username, c.Password, c.Host)); err != nil {
			return err
		}
	}
	if err = client.Mail(c.From); err != nil {
		return err
	}
	if err = client.Rcpt(c.To); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nDate: %s\r\nMessage-ID: <logscope-%d-%d@%s>\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n%s\r\n", c.From, c.To, mime.QEncoding.Encode("UTF-8", title), time.Now().Format(time.RFC1123Z), id, time.Now().UnixNano(), c.Host, strings.ReplaceAll(body, "\n", "\r\n"))
	if err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	client.Quit()
	return nil
}
