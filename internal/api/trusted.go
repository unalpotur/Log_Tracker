package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
)

func proxyNetworks(raw string) ([]netip.Prefix, error) {
	var result []netip.Prefix
	if strings.TrimSpace(raw) == "" {
		return result, nil
	}
	for node := range strings.SplitSeq(raw, ",") {
		value := strings.TrimSpace(node)
		if addr, err := netip.ParseAddr(value); err == nil {
			addr = addr.Unmap()
			result = append(result, netip.PrefixFrom(addr, addr.BitLen()))
			continue
		}
		network, err := netip.ParsePrefix(value)
		if err != nil || network.Bits() == 0 {
			return nil, errors.New("LOGSCOPE_TRUSTED_PROXIES içinde tam IP veya sınırlı CIDR belirtin")
		}
		result = append(result, network.Masked())
	}
	return result, nil
}

func (s *Server) trusted(ip netip.Addr) bool {
	for _, network := range s.proxies {
		if network.Contains(ip.Unmap()) {
			return true
		}
	}
	return false
}
func (s *Server) forwarded(r *http.Request) *http.Request {
	if len(s.proxies) == 0 {
		return r
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !s.trusted(peer.Addr()) {
		return r
	}
	chain := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
	if len(chain) > 32 {
		return r
	}
	for i := len(chain) - 1; i >= 0; i-- {
		ip, err := netip.ParseAddr(strings.TrimSpace(chain[i]))
		if err != nil || ip.Zone() != "" {
			return r
		}
		if !s.trusted(ip) {
			next := r.WithContext(r.Context())
			next.RemoteAddr = net.JoinHostPort(ip.Unmap().String(), "0")
			return next
		}
	}
	return r
}

// Only the address resolved by forwarded() participates in sign-in limits.
type loginOrigin struct{ username, ip string }
type loginLimit struct {
	failures int
	last     time.Time
	until    time.Time
}

func loginName(username string) string {
	name := strings.ToLower(strings.TrimSpace(username))
	if name == "" {
		return owner.Username
	}
	if len(name) > 48 {
		return ""
	}
	return name
}

func loginIP(r *http.Request) string {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	return peer.Addr().Unmap().String()
}

const (
	loginWindow = 5 * time.Minute
	addressTTL  = 30 * 24 * time.Hour
)

type confirmedAddress struct {
	userID int64
	ip     string
	at     time.Time
}

// Called under accessMu after password and any required factor have passed.
// Never remember a configured proxy itself when client resolution failed.
func (s *Server) rememberSignIn(u identity, ip string, t time.Time) {
	addr, err := netip.ParseAddr(ip)
	if err != nil || s.trusted(addr) {
		return
	}
	known := slices.DeleteFunc(s.knownSignIns[u.Username], func(a confirmedAddress) bool {
		return a.ip == ip || a.userID != u.ID || t.Sub(a.at) >= addressTTL
	})
	if len(known) >= 8 {
		known = known[1:]
	}
	s.knownSignIns[u.Username] = append(known, confirmedAddress{u.ID, ip, t})
}

// accessMu serializes this check through authentication. Charge only rejected
// credentials. A 429 cannot prolong the window, and a familiar address skips
// only this aggregate check, never the per-IP or per-origin checks.
func (s *Server) signInWindow(w http.ResponseWriter, username, ip string, t time.Time) (reject func(), ok bool) {
	name := loginName(username)
	for _, a := range s.knownSignIns[name] {
		if a.ip == ip && t.Sub(a.at) < addressTTL {
			return func() {}, true
		}
	}
	for user, times := range s.unfamiliarFailures {
		for len(times) > 0 && t.Sub(times[0]) >= loginWindow {
			times = times[1:]
		}
		if len(times) == 0 {
			delete(s.unfamiliarFailures, user)
		} else {
			s.unfamiliarFailures[user] = times
		}
	}
	times := s.unfamiliarFailures[name]
	if len(times) >= 12 {
		remaining := times[0].Add(loginWindow).Sub(t)
		w.Header().Set("Retry-After", strconv.Itoa(int((remaining+time.Second-1)/time.Second)))
		fail(w, 429, "Bu hesap için çok fazla giriş denemesi yapıldı. Biraz bekleyip tekrar deneyin.")
		return nil, false
	}
	return func() { s.unfamiliarFailures[name] = append(times, t) }, true
}

func (s *Server) reserveAccount(w http.ResponseWriter, username, ip string, t time.Time) (func(), bool) {
	key := loginOrigin{loginName(username), ip}
	for name, b := range s.accountAttempts {
		if t.Sub(b.last) > 30*time.Minute {
			delete(s.accountAttempts, name)
		}
	}
	b := s.accountAttempts[key]
	if t.Before(b.until) {
		w.Header().Set("Retry-After", strconv.Itoa(int(b.until.Sub(t)/time.Second)+1))
		fail(w, 429, "Bu adresten hesap için çok fazla deneme yapıldı. Biraz bekleyip tekrar deneyin.")
		return nil, false
	}
	b.failures++
	b.last = t
	if b.failures >= 6 {
		b.until = t.Add((15 * time.Second) << min(b.failures-6, 6))
	}
	s.accountAttempts[key] = b
	return func() { delete(s.accountAttempts, key) }, true
}
