package argon2id

import (
	"strings"
	"testing"

	"github.com/almageste/graphorama/internal/contracttest"
)

func TestContract(t *testing.T) { contracttest.PasswordHasher(t, New()) }

func TestFormatPHC(t *testing.T) {
	h, err := New().Hash("passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(h, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Errorf("hash: %s", h)
	}
}

// A hash made with other settings (older or stronger) can still be verified.
func TestOtherParams(t *testing.T) {
	h, err := Hasher{Params: Params{MemoryKiB: 8 * 1024, Time: 3, Threads: 2}}.Hash("passphrase")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := New().Verify(h, "passphrase"); err != nil || !ok {
		t.Errorf("%v, %v", ok, err)
	}
}

// Vector produced by the reference tool (argon2 from phc-winner-argon2): echo -n password | argon2
// somesalt -id -t 2 -m 16 -p 1 -l 32 -e
func TestReferenceVector(t *testing.T) {
	ref := "$argon2id$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc"
	if ok, err := New().Verify(ref, "password"); err != nil || !ok {
		t.Errorf("%v, %v", ok, err)
	}
}

func TestRejectsAbusiveParams(t *testing.T) {
	for _, h := range []string{
		"$argon2id$v=19$m=4194304,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=19$m=65536,t=1000,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2i$v=19$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
		"$argon2id$v=16$m=65536,t=2,p=1$c29tZXNhbHQ$CTFhFdXPJO1aFaMaO6Mm5c8y7cJHAph8ArZWb2GRPPc",
	} {
		if ok, err := New().Verify(h, "password"); err == nil || ok {
			t.Errorf("%s: %v, %v", h, ok, err)
		}
	}
}
