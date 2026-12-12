// Package system provides the real clock and identifier generator.
package system

import (
	"crypto/rand"
	"time"
)

type Clock struct{}

func (Clock) Now() time.Time { return time.Now().UTC() }

// UUIDGenerator produces version 4 UUIDs.
type UUIDGenerator struct{}

func (UUIDGenerator) NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:]) // never returns an error (crypto/rand)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, v := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[v>>4], hex[v&0x0f])
	}
	return string(out)
}
