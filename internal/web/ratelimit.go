package web

import (
	"net/netip"
	"sync"
	"time"
)

// rateLimiter counts the requests per client over a fixed window. It protects what costs a call to
// an external service (opening a Stripe payment): a script cannot create thousands of sessions and
// use up the provider's limit for real buyers. In memory: with several instances, the limit applies
// per instance.
type rateLimiter struct {
	limit  int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	clients map[string]*rateWindow
}

type rateWindow struct {
	start time.Time
	count int
}

// maxRateClients bounds the memory: beyond it, finished windows are forgotten.
const maxRateClients = 10000

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{limit: limit, window: window, now: time.Now, clients: map[string]*rateWindow{}}
}

// allow counts a request of the client and says whether it stays within the limit.
func (l *rateLimiter) allow(client string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.clients) >= maxRateClients {
		for k, w := range l.clients {
			if now.Sub(w.start) >= l.window {
				delete(l.clients, k)
			}
		}
	}
	w, ok := l.clients[client]
	if !ok || now.Sub(w.start) >= l.window {
		if !ok && len(l.clients) >= maxRateClients {
			// Table full of current windows: a surge of clients, all limited together.
			client = "*"
			if w, ok = l.clients[client]; ok && now.Sub(w.start) < l.window {
				w.count++
				return w.count <= l.limit
			}
		}
		l.clients[client] = &rateWindow{start: now, count: 1}
		return true
	}
	w.count++
	return w.count <= l.limit
}

// rateKey groups IPv6 addresses by /64: a single subscriber has thousands of them.
func rateKey(addr string) string {
	a, err := netip.ParseAddr(addr)
	if err != nil {
		return addr
	}
	if a.Is6() {
		p, _ := a.Prefix(64)
		return p.String()
	}
	return a.String()
}
