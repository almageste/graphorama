package memory

import (
	"fmt"
	"sync"

	"github.com/almageste/graphorama/internal/app"
)

// SecretBox keeps the secrets in memory and hands out numbers in their place. Off simulates a server
// without a key.
type SecretBox struct {
	Off   bool
	mu    sync.Mutex
	items map[string][2]string // sealed value → text and context
}

var _ app.SecretBox = (*SecretBox)(nil)

func (b *SecretBox) Configured() bool { return !b.Off }

func (b *SecretBox) Seal(plaintext, context string) (string, error) {
	if b.Off {
		return "", app.ErrNoSecretsKey
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.items == nil {
		b.items = map[string][2]string{}
	}
	sealed := fmt.Sprintf("%smemory-%04d", app.SealedPrefix, len(b.items)+1)
	b.items[sealed] = [2]string{plaintext, context}
	return sealed, nil
}

func (b *SecretBox) Open(sealed, context string) (string, error) {
	if b.Off {
		return "", app.ErrNoSecretsKey
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	item, ok := b.items[sealed]
	if !ok || item[1] != context {
		return "", app.ErrUnreadableSecret
	}
	return item[0], nil
}
