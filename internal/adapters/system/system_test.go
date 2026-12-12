package system

import (
	"regexp"
	"testing"
)

func TestUUIDGenerator(t *testing.T) {
	v4 := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for range 1000 {
		id := UUIDGenerator{}.NewID()
		if !v4.MatchString(id) || seen[id] {
			t.Fatalf("invalid or duplicate UUID: %s", id)
		}
		seen[id] = true
	}
}
