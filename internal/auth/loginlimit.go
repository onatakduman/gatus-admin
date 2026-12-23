package auth

import (
	"net/http"
	"net/netip"
	"sync"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

const (
	loginWindow       = 15 * time.Minute
	loginMaxPerClient = 5
	loginMaxTotal     = 50
)

// LoginLimiter caps failed logins per client and across all clients. The client
// address comes from X-Forwarded-For, which someone who can reach the panel
// without going through the proxy may forge; the total cap holds regardless.
// The price is that a distributed attack can keep everyone from signing in
// until the window ends. Sessions that are already open are not affected.
type LoginLimiter struct {
	mu      sync.Mutex
	now     func() time.Time
	total   attempts
	clients map[string]*attempts
}

type attempts struct {
	count int
	until time.Time
}

func NewLoginLimiter() *LoginLimiter {
	return &LoginLimiter{now: time.Now, clients: map[string]*attempts{}}
}

// Reserve counts an attempt before the password is checked, so parallel
// requests cannot slip through together. When the attempt is refused it returns
// how long to wait.
func (l *LoginLimiter) Reserve(client string) (wait time.Duration, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	// At most loginMaxTotal clients are added per window, so this stays small.
	for k, a := range l.clients {
		if !now.Before(a.until) {
			delete(l.clients, k)
		}
	}
	if !now.Before(l.total.until) {
		l.total = attempts{until: now.Add(loginWindow)}
	}

	c := l.clients[client]
	if c != nil && c.count >= loginMaxPerClient {
		return c.until.Sub(now), false
	}
	if l.total.count >= loginMaxTotal {
		return l.total.until.Sub(now), false
	}
	if c == nil {
		c = &attempts{until: now.Add(loginWindow)}
		l.clients[client] = c
	}
	c.count++
	l.total.count++
	return 0, true
}

// Succeeded gives back the reserved attempt and clears the client's failures.
func (l *LoginLimiter) Succeeded(client string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.clients, client)
	if l.total.count > 0 {
		l.total.count--
	}
}

// ClientIP resolves the client address for ClientKey. X-Forwarded-For is read
// from the right and only while the hop that wrote it is on a private network,
// where the reverse proxy lives. Unlike middleware.RealIP it ignores X-Real-IP
// and True-Client-IP, which proxies pass through from the client.
var ClientIP = middleware.ClientIPFromXFF(
	"127.0.0.0/8", "::1/128",
	"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7",
)

// ClientKey identifies the client for LoginLimiter. IPv6 is cut to its /64,
// since one subscriber usually controls the whole block.
func ClientKey(r *http.Request) string {
	ip := middleware.GetClientIPAddr(r.Context())
	if !ip.IsValid() {
		// Every hop was private: fall back to the direct peer.
		ap, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return "unknown"
		}
		ip = ap.Addr().Unmap()
	}
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}
