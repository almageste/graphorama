package stripe

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/app"
)

// webhookEvents are the events that ParseWebhook reads.
var webhookEvents = []string{"checkout.session.completed", "checkout.session.async_payment_succeeded"}

// webhookAPIVersion freezes the format of the notifications, whatever the default version of the
// account.
const webhookAPIVersion = "2025-03-31.basil"

// Connector connects the Stripe account of a portfolio from its key (F-47).
type Connector struct {
	// APIBase replaces Stripe's API (fake Stripe); empty: DefaultAPIBase.
	APIBase    string
	HTTPClient *http.Client
}

var _ app.PaymentConnector = Connector{}

func (c Connector) Name() string { return "stripe" }

func (c Connector) TestMode(key string) (bool, error) {
	switch {
	case strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) || len(key) > 500:
	case hasPrefix(key, "sk_test_", "rk_test_"):
		return true, nil
	case hasPrefix(key, "sk_live_", "rk_live_"):
		if c.APIBase != "" && c.APIBase != DefaultAPIBase {
			return false, fmt.Errorf("%w: live key with a fake Stripe", app.ErrPaymentKey)
		}
		return false, nil
	}
	return false, app.ErrPaymentKey
}

// errNotFound: the object does not exist in the account of the key.
var errNotFound = errors.New("not found at Stripe")

func (c Connector) call(ctx context.Context, key, method, path string, form url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(cmp.Or(c.APIBase, DefaultAPIBase), "/")+path, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	client := c.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", app.ErrPaymentUnavailable, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("%w: %v", app.ErrPaymentUnavailable, err)
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Message, Param string } `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		kind := app.ErrPaymentUnavailable
		switch {
		case resp.StatusCode == http.StatusUnauthorized:
			kind = app.ErrPaymentKey
		case resp.StatusCode == http.StatusForbidden:
			kind = app.ErrPaymentKeyRights
		case resp.StatusCode == http.StatusNotFound:
			kind = errNotFound
		case resp.StatusCode == http.StatusBadRequest && e.Error.Param == "url":
			kind = app.ErrPaymentAddress
		}
		return fmt.Errorf("%w: Stripe replied %s: %s", kind, resp.Status, e.Error.Message)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("%w: unreadable reply from Stripe", app.ErrPaymentUnavailable)
	}
	return nil
}

func (c Connector) Connect(ctx context.Context, key, webhookURL string) (app.ConnectedAccount, error) {
	test, err := c.TestMode(key)
	if err != nil {
		return app.ConnectedAccount{}, err
	}
	// A key without the right to open payments would only fail in front of the first buyer.
	if err := c.call(ctx, key, http.MethodGet, "/v1/checkout/sessions?limit=1", nil, nil); err != nil {
		return app.ConnectedAccount{}, err
	}
	f := url.Values{"url": {webhookURL}, "enabled_events[]": webhookEvents, "api_version": {webhookAPIVersion}, "description": {"Graphorama"}}
	var e struct{ ID, Secret string }
	if err := c.call(ctx, key, http.MethodPost, "/v1/webhook_endpoints", f, &e); err != nil {
		return app.ConnectedAccount{}, err
	}
	if e.ID == "" || !strings.HasPrefix(e.Secret, "whsec_") {
		return app.ConnectedAccount{}, fmt.Errorf("%w: webhook without a secret", app.ErrPaymentUnavailable)
	}
	return app.ConnectedAccount{WebhookSecret: e.Secret, EndpointRef: e.ID, TestMode: test}, nil
}

func (c Connector) Owns(ctx context.Context, key, ref, webhookURL string) (bool, error) {
	if _, err := c.TestMode(key); err != nil {
		return false, err
	}
	var e struct{ URL, Status string }
	err := c.call(ctx, key, http.MethodGet, "/v1/webhook_endpoints/"+url.PathEscape(ref), nil, &e)
	if errors.Is(err, errNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if e.URL != webhookURL || e.Status != "enabled" {
		return false, nil
	}
	// The renewed key must also open payments, as in Connect.
	return true, c.call(ctx, key, http.MethodGet, "/v1/checkout/sessions?limit=1", nil, nil)
}

func (c Connector) Disconnect(ctx context.Context, key, ref string) error {
	err := c.call(ctx, key, http.MethodDelete, "/v1/webhook_endpoints/"+url.PathEscape(ref), nil, nil)
	if errors.Is(err, errNotFound) {
		return nil
	}
	return err
}
