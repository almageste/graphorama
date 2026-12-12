package domain

import (
	"regexp"
	"strings"
)

var portSuffix = regexp.MustCompile(`:\d+$`)

// NormalizeHostname prepares a Host header for finding the portfolio (F-50): lowercase, no port, no
// final dot. Returns "" if nothing is usable.
func NormalizeHostname(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if strings.HasPrefix(h, "[") { // IPv6: “[::1]:3000”
		if end := strings.Index(h, "]"); end >= 0 {
			h = h[:end+1]
		}
	} else {
		h = portSuffix.ReplaceAllString(h, "")
	}
	return strings.TrimSuffix(h, ".")
}
