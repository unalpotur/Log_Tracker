package api

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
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

// A failed password must not reserve the account on somebody else's
// connection. Only the address resolved by forwarded() participates.
type loginOrigin struct{ username, ip string }
type loginLimit struct {
	failures int
	last     time.Time
	until    time.Time
}

func (s *Server) reserveAccount(w http.ResponseWriter, username, ip string, t time.Time) (func(), bool) {
	name := strings.ToLower(strings.TrimSpace(username))
	if name == "" {
		name = owner.Username
	}
	if len(name) > 48 {
		name = "invalid-name"
	}
	key := loginOrigin{name, ip}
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
