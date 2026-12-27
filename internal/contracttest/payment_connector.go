package contracttest

import (
	"context"
	"errors"
	"testing"

	"github.com/almageste/graphorama/internal/app"
)

// ConnectorKeys are the keys that the simulator of the provider knows.
type ConnectorKeys struct {
	// Key and Renewed belong to the same account, Other to another one.
	Key, Renewed, Other string
	// Malformed is not a key; Unknown looks like one but is refused; Limited lacks a permission.
	Malformed, Unknown, Limited string
	SetDown                     func(down bool)
}

// PaymentConnector checks the contract of app.PaymentConnector (F-47).
func PaymentConnector(t *testing.T, newConnector func(t *testing.T) (app.PaymentConnector, ConnectorKeys)) {
	ctx := context.Background()
	const url = "https://photos.example.com/webhooks/pay/a/1"
	c, k := newConnector(t)
	if c.Name() == "" {
		t.Error("connector without a name")
	}
	if test, err := c.TestMode(k.Key); err != nil || !test {
		t.Errorf("mode of a test key: %v, %v", test, err)
	}
	a, err := c.Connect(ctx, k.Key, url)
	if err != nil || a.EndpointRef == "" || a.WebhookSecret == "" || !a.TestMode {
		t.Fatalf("connected account: %+v, %v", a, err)
	}
	if b, err := c.Connect(ctx, k.Key, url+"0"); err != nil || b.EndpointRef == a.EndpointRef || b.WebhookSecret == a.WebhookSecret {
		t.Errorf("second webhook of the account: %+v, %v", b, err)
	}
	for name, x := range map[string]struct {
		key, url string
		want     bool
	}{
		"same key":                 {k.Key, url, true},
		"renewed key":              {k.Renewed, url, true},
		"key of another account":   {k.Other, url, false},
		"webhook at another place": {k.Key, url + "1", false},
	} {
		if got, err := c.Owns(ctx, x.key, a.EndpointRef, x.url); err != nil || got != x.want {
			t.Errorf("%s: %v, %v", name, got, err)
		}
	}
	if _, err := c.TestMode(k.Malformed); !errors.Is(err, app.ErrPaymentKey) {
		t.Errorf("malformed key: %v", err)
	}
	for name, x := range map[string]struct {
		key string
		err error
	}{
		"malformed key":         {k.Malformed, app.ErrPaymentKey},
		"unknown key":           {k.Unknown, app.ErrPaymentKey},
		"key without the right": {k.Limited, app.ErrPaymentKeyRights},
	} {
		if _, err := c.Connect(ctx, x.key, url); !errors.Is(err, x.err) {
			t.Errorf("%s: %v", name, err)
		}
		if ok, err := c.Owns(ctx, x.key, a.EndpointRef, url); ok || !errors.Is(err, x.err) {
			t.Errorf("%s, owner: %v, %v", name, ok, err)
		}
	}
	k.SetDown(true)
	if _, err := c.Connect(ctx, k.Key, url); !errors.Is(err, app.ErrPaymentUnavailable) {
		t.Errorf("outage: %v", err)
	}
	k.SetDown(false)
	for range 2 { // the second time, there is nothing left to delete
		if err := c.Disconnect(ctx, k.Key, a.EndpointRef); err != nil {
			t.Errorf("disconnection: %v", err)
		}
	}
	if ok, err := c.Owns(ctx, k.Key, a.EndpointRef, url); ok || err != nil {
		t.Errorf("deleted webhook: %v, %v", ok, err)
	}
}
