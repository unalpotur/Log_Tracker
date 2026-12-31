// Package notify delivers incident metadata. Collectors never receive credentials.
package notify

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"strings"
)

type Config struct {
	SigningKey      string `json:"signingKey,omitempty"`
	Signed          bool   `json:"signed,omitempty"`
	ClearSigningKey bool   `json:"clearSigningKey,omitempty"`
	Enabled         bool   `json:"enabled"`
	URL             string `json:"url,omitempty"`
	Token           string `json:"token,omitempty"`
	Chat            string `json:"chat,omitempty"`
	Host            string `json:"host,omitempty"`
	Port            int    `json:"port,omitempty"`
	Mode            string `json:"mode,omitempty"`
	Username        string `json:"username,omitempty"`
	Password        string `json:"password,omitempty"`
	From            string `json:"from,omitempty"`
	To              string `json:"to,omitempty"`
}

var bot = regexp.MustCompile(`^[0-9]{4,20}:[a-zA-Z0-9_-]{20,100}$`)
var chat = regexp.MustCompile(`^(-?[0-9]{1,20}|@[A-Za-z0-9_]{5,32})$`)
var host = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9.-]*$`)

func address(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && len(s) <= 254
}

// A blank credential preserves the old value only for the original endpoint.
func (c Config) Merge(kind string, old Config) (Config, error) {
	for _, s := range []string{c.URL, c.Token, c.Chat, c.Host, c.Mode, c.Username, c.Password, c.From, c.To, c.SigningKey} {
		if len(s) > 2048 || strings.ContainsAny(s, "\r\n\x00") {
			return Config{}, errors.New("Geçersiz bildirim alanı.")
		}
	}
	switch kind {
	case "telegram":
		if c.Token == "" {
			c.Token = old.Token
		}
		if !bot.MatchString(c.Token) || !chat.MatchString(c.Chat) {
			return Config{}, errors.New("Bot anahtarını ve sohbet kimliğini kontrol edin.")
		}
		return Config{Enabled: c.Enabled, Token: c.Token, Chat: c.Chat}, nil
	case "webhook":
		if c.URL == "" {
			c.URL = old.URL
		}
		u, err := url.Parse(c.URL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(u.Hostname()) > 253 {
			return Config{}, errors.New("Webhook için HTTPS adresi girin.")
		}
		if c.SigningKey != "" && (len(c.SigningKey) < 32 || c.ClearSigningKey) {
			return Config{}, errors.New("İmza anahtarı en az 32 bayt olmalı.")
		}
		if !c.ClearSigningKey && c.SigningKey == "" && old.SigningKey != "" {
			if c.URL != old.URL {
				return Config{}, errors.New("Hedef değişti. İmza anahtarını yeniden girin veya imzalamayı kapatın.")
			}
			c.SigningKey = old.SigningKey
		}
		return Config{Enabled: c.Enabled, URL: c.URL, SigningKey: c.SigningKey}, nil
	case "email":
		if len(c.Host) > 253 || (!host.MatchString(c.Host) && net.ParseIP(c.Host) == nil) || c.Port < 1 || c.Port > 65535 ||
			(c.Mode != "starttls" && c.Mode != "tls") || !address(c.From) || !address(c.To) {
			return Config{}, errors.New("SMTP sunucusu, port, TLS ve e-posta adreslerini kontrol edin.")
		}
		if c.Password == "" && c.Host == old.Host && c.Port == old.Port && c.Username == old.Username && c.Mode == old.Mode {
			c.Password = old.Password
		}
		if (c.Username == "") != (c.Password == "") {
			return Config{}, errors.New("SMTP kullanıcısını ve parolayı birlikte girin. Sunucu değiştiyse parolayı yeniden girin.")
		}
		c.SigningKey, c.Signed, c.ClearSigningKey = "", false, false
		c.Token = ""
		c.URL = ""
		c.Chat = ""
		return c, nil
	}
	return Config{}, errors.New("Geçersiz bildirim kanalı.")
}

func (c Config) Public() Config {
	c.Signed = c.SigningKey != ""
	c.SigningKey = ""
	c.Token = ""
	c.Password = ""
	c.URL = ""
	return c
}

func (c Config) Destination(kind string) string {
	switch kind {
	case "email":
		return c.To
	case "telegram":
		return c.Chat
	default:
		u, err := url.Parse(c.URL)
		if err != nil {
			return ""
		}
		return u.Host
	}
}

// Keep the encryption key out of SQLite and of database-only exports.
type Vault struct{ aead cipher.AEAD }

func OpenVault(path string, existing bool) (Vault, error) {
	key := make([]byte, 32)
	if path == ":memory:" {
		rand.Read(key)
	} else {
		name := path + ".notifications.key"
		info, err := os.Lstat(name)
		if errors.Is(err, os.ErrNotExist) && !existing {
			rand.Read(key)
			f, e := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				return Vault{}, e
			}
			_, e = f.Write(key)
			if e == nil {
				e = f.Sync()
			}
			closeErr := f.Close()
			if e != nil || closeErr != nil {
				return Vault{}, errors.New("Bildirim anahtarı yazılamadı.")
			}
		} else {
			if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 32 {
				return Vault{}, errors.New("Bildirim anahtarı eksik veya izinleri hatalı. Veritabanının .notifications.key dosyasını 0600 izniyle geri yükleyin.")
			}
			key, err = os.ReadFile(name)
			if err != nil {
				return Vault{}, err
			}
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return Vault{}, err
	}
	gcm, err := cipher.NewGCMWithRandomNonce(block)
	return Vault{gcm}, err
}
func (v Vault) Seal(kind string, c Config) ([]byte, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	return v.aead.Seal(nil, nil, raw, []byte(kind)), nil
}
func (v Vault) Read(kind string, data []byte) (Config, error) {
	var c Config
	raw, err := v.aead.Open(nil, nil, data, []byte(kind))
	if err != nil {
		return c, errors.New("Bildirim ayarları okunamadı. Anahtarı kontrol edin.")
	}
	err = json.Unmarshal(raw, &c)
	return c, err
}

// Separate context strings bind opaque values to the owning account.
func (v Vault) SealSecret(context, secret string) ([]byte, error) {
	if v.aead == nil {
		return nil, errors.New("merkez anahtarı kullanılamıyor")
	}
	return v.aead.Seal(nil, nil, []byte(secret), []byte(context)), nil
}
func (v Vault) OpenSecret(context string, data []byte) (string, error) {
	if v.aead == nil {
		return "", errors.New("merkez anahtarı kullanılamıyor")
	}
	result, err := v.aead.Open(nil, nil, data, []byte(context))
	return string(result), err
}
