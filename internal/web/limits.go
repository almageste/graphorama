package web

import (
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// Rate limit of each client over the whole site (B12). A gallery page costs one request and a few
// theme files (images come from Object Storage): the limit leaves plenty of room to a visitor and
// stops a script that chains requests, each one waking the database. In memory: with several
// instances, it applies per instance.
const (
	requestRateLimit  = 600
	requestRateWindow = time.Minute
)

// limitRequests answers 429 to a client over the limit.
func (s *server) limitRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.requestLimiter.allow(rateKey(s.clientAddr(r))) {
			w.Header().Set("Retry-After", strconv.Itoa(int(requestRateWindow.Seconds())))
			w.Header().Set("Cache-Control", "no-store")
			http.Error(w, s.visitorTr(r).T("Too many requests: try again in a minute."), http.StatusTooManyRequests)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// healthTTL: lifetime of the /healthz report. Each report queries the database and both buckets; a
// repeated anonymous probe now costs only one call every few seconds. A variable for the tests.
var healthTTL = 10 * time.Second

type healthCache struct {
	mu     sync.Mutex
	at     time.Time
	report app.HealthReport
	now    func() time.Time
}

// get returns the last report if it is less than healthTTL old, otherwise computes a new one.
func (c *healthCache) get(compute func() app.HealthReport) app.HealthReport {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if c.now != nil {
		now = c.now()
	}
	if !c.at.IsZero() && now.Sub(c.at) < healthTTL {
		return c.report
	}
	c.report, c.at = compute(), now
	return c.report
}
