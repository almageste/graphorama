package memory

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"github.com/almageste/graphorama/internal/app"
)

// PaymentConnector connects accounts in memory. A key is “<test|live>-<account>-<anything>”: the
// webhooks belong to the account. A key ending with “-limited” lacks a permission.
type PaymentConnector struct {
	Down  bool
	mu    sync.Mutex
	n     int
	hooks map[string][2]string // reference → account and address
}

var _ app.PaymentConnector = (*PaymentConnector)(nil)

func (c *PaymentConnector) Name() string { return "memory" }

func (c *PaymentConnector) TestMode(key string) (bool, error) {
	mode, rest, ok := strings.Cut(key, "-")
	if !ok || rest == "" || (mode != "test" && mode != "live") {
		return false, app.ErrPaymentKey
	}
	return mode == "test", nil
}

func (c *PaymentConnector) check(key string) (account string, test bool, err error) {
	if test, err = c.TestMode(key); err != nil {
		return "", false, err
	}
	parts := strings.SplitN(key, "-", 3)
	switch {
	case c.Down:
		return "", false, app.ErrPaymentUnavailable
	case parts[1] == "unknown":
		return "", false, app.ErrPaymentKey
	case strings.HasSuffix(key, "-limited"):
		return "", false, app.ErrPaymentKeyRights
	}
	return parts[0] + "-" + parts[1], test, nil
}

func (c *PaymentConnector) Connect(_ context.Context, key, url string) (app.ConnectedAccount, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	account, test, err := c.check(key)
	if err != nil {
		return app.ConnectedAccount{}, err
	}
	if c.hooks == nil {
		c.hooks = map[string][2]string{}
	}
	c.n++
	ref := fmt.Sprintf("hook-%d", c.n)
	c.hooks[ref] = [2]string{account, url}
	return app.ConnectedAccount{WebhookSecret: "secret-of-" + ref, EndpointRef: ref, TestMode: test}, nil
}

func (c *PaymentConnector) Owns(_ context.Context, key, ref, url string) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	account, _, err := c.check(key)
	return err == nil && c.hooks[ref] == [2]string{account, url}, err
}

func (c *PaymentConnector) Disconnect(_ context.Context, key, ref string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	account, _, err := c.check(key)
	if err == nil && c.hooks[ref][0] == account {
		delete(c.hooks, ref)
	}
	return err
}

// Hooks counts the webhooks in place.
func (c *PaymentConnector) Hooks() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.hooks)
}
