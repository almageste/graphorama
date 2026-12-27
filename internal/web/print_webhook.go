package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// PrintWebhook describes the endpoint for the notifications of the print provider (F-43): one address
// per portfolio, “Path/<portfolio>”.
type PrintWebhook struct {
	// Path is the start of the address (“/webhooks/gelato”).
	Path string
	// SignatureHeader is the header carrying the signature.
	SignatureHeader string
}

func (s *server) registerPrintWebhook(mux *http.ServeMux) {
	if s.opts.PrintWebhook != nil && s.opts.PrintOrder != nil {
		mux.HandleFunc("POST "+s.opts.PrintWebhook.Path+"/{portfolio}", s.printWebhook)
	}
}

// printWebhook updates an order from a notification (S-06). A 4xx reply is final, the provider
// repeats the notification after a 5xx.
func (s *server) printWebhook(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxWebhookBody))
	if err != nil {
		http.Error(w, "notification too long or unreadable", http.StatusBadRequest)
		return
	}
	pid := domain.PortfolioID(r.PathValue("portfolio"))
	// Gelato waits for 30 seconds.
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	res, err := s.opts.PrintOrder.Notified(ctx, pid, payload, r.Header.Get(s.opts.PrintWebhook.SignatureHeader))
	switch {
	case errors.Is(err, app.ErrNoPrintAccount):
		http.Error(w, "unknown print account", http.StatusNotFound)
		return
	case errors.Is(err, app.ErrInvalidWebhook):
		s.opts.Logger.WarnContext(ctx, "print notification refused", "portfolio", string(pid), "err", err)
		http.Error(w, "signature refused", http.StatusBadRequest)
		return
	case errors.Is(err, app.ErrUnexpectedPrint):
		s.opts.Logger.ErrorContext(ctx, "unexpected print notification", "portfolio", string(pid), "err", err)
		http.Error(w, "unexpected content", http.StatusBadRequest)
		return
	case err != nil:
		s.opts.Logger.ErrorContext(ctx, "print notification not handled", "portfolio", string(pid), "err", err)
		http.Error(w, "notification not handled", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, `{"received":true}`)
	if res.Changed {
		s.opts.Logger.InfoContext(ctx, "print order followed", "portfolio", string(pid), "order", string(res.OrderID), "state", string(res.State))
	}
	if res.Problem != "" && s.opts.NotifyOrder != nil {
		ctx := context.WithoutCancel(r.Context())
		s.background(func() {
			ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
			defer cancel()
			if err := s.opts.NotifyOrder.PrintFailed(ctx, pid, res.OrderID, res.Problem, s.baseURL); err != nil {
				s.opts.Logger.ErrorContext(ctx, "print state email", "order", string(res.OrderID), "err", err)
			}
		})
	}
}
