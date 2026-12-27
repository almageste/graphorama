package web

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/almageste/graphorama/internal/app"
)

// Payment account of the portfolio (F-47). The key is typed once and never shown again; since it
// decides who receives the money, the password is asked at each change.

// AdminPayment groups the use cases of the “Payment” page.
type AdminPayment struct {
	Manage  app.ManagePaymentAccount
	Confirm app.ConfirmPassword
}

// PaymentView is the model of the page.
type PaymentView struct {
	// Connected: the portfolio has its own account, whose key ends with KeyHint.
	Connected, TestMode, Unreadable bool
	KeyHint, Since                  string
	// Server: the portfolio is paid on the account set by the person who runs the server.
	Server bool
	// CanStore: the server can keep a key (SECRETS_KEY).
	CanStore bool
	// Email of the signed-in account, for password managers.
	Email string
}

func (s *server) registerAdminPayment(admin *http.ServeMux) {
	if s.opts.Admin.Payment == nil {
		return
	}
	admin.HandleFunc("GET /admin/payment", s.withAdmin(s.adminPayment))
	admin.HandleFunc("POST /admin/payment", s.withAdmin(s.adminPaymentConnect))
	admin.HandleFunc("POST /admin/payment/disconnect", s.withAdmin(s.adminPaymentDisconnect))
}

func (s *server) renderPayment(w http.ResponseWriter, r *http.Request, status int, a adminRequest, notice, message string) {
	st, err := s.opts.Admin.Payment.Manage.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := PaymentView{Server: st.Server, CanStore: st.CanStore, Unreadable: st.Unreadable, Email: a.Identity.User.Email}
	if acc := st.Account; acc != nil {
		v.Connected, v.TestMode, v.KeyHint, v.Since = true, acc.TestMode, acc.KeyHint, a.Date(acc.CreatedAt)
	}
	data := s.adminPage(a, a.T("Payment"), "payment", v)
	data.Notice, data.Error = notice, message
	s.renderAdmin(w, r, status, "payment", data)
}

func (s *server) adminPayment(w http.ResponseWriter, r *http.Request, a adminRequest) {
	notice := ""
	switch r.URL.Query().Get("ok") {
	case "connected":
		notice = a.T("Stripe account connected. The Order button appears on the site within a minute.")
	case "disconnected":
		notice = a.T("Stripe account disconnected. The key is erased from this server.")
	}
	s.renderPayment(w, r, http.StatusOK, a, notice, "")
}

func (s *server) adminPaymentConnect(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p := s.opts.Admin.Payment
	err := p.Confirm.Execute(r.Context(), a.Identity, r.PostFormValue("password"))
	if err == nil {
		err = p.Manage.Connect(r.Context(), a.Portfolio.ID, r.PostFormValue("key"))
	}
	s.paymentDone(w, r, a, err, "connected")
}

func (s *server) adminPaymentDisconnect(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p := s.opts.Admin.Payment
	err := p.Confirm.Execute(r.Context(), a.Identity, r.PostFormValue("password"))
	if err == nil {
		// Already disconnected, in another tab: the result is the one expected.
		if err = p.Manage.Withdraw(r.Context(), a.Portfolio.ID); errors.Is(err, app.ErrNoPaymentAccount) {
			err = nil
		}
	}
	s.paymentDone(w, r, a, err, "disconnected")
}

func (s *server) paymentDone(w http.ResponseWriter, r *http.Request, a adminRequest, err error, done string) {
	if err == nil {
		s.opts.Logger.Info("payment account "+done, "portfolio", a.Portfolio.Slug, "user", string(a.Identity.User.ID))
		s.redirect(w, r, "/admin/payment?ok="+done, http.StatusSeeOther)
		return
	}
	status, message := http.StatusUnprocessableEntity, ""
	switch {
	case errors.Is(err, app.ErrInvalidCredentials):
		message = a.T("Wrong current password.")
	case errors.Is(err, app.ErrTooManyAttempts):
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", fmt.Sprint(int(app.ThrottleWindow.Seconds())))
		message = a.T("Too many tries of the current password: try again in 15 minutes.")
	case errors.Is(err, app.ErrNoSecretsKey):
		message = a.T("This server cannot keep a Stripe key yet: the person who runs it must first set SECRETS_KEY.")
	case errors.Is(err, app.ErrLiveKeyNeedsHTTPS):
		message = a.T("A live key moves real money: it is only accepted on a site served over https.")
	case errors.Is(err, app.ErrPaymentKeyRights):
		message = a.T("This key lacks a permission: allow writing for Checkout Sessions and for Webhook Endpoints, then try again.")
	case errors.Is(err, app.ErrPaymentKey):
		message = a.T("Stripe does not accept this key. Copy the whole secret key: it starts with sk_ or rk_.")
	case errors.Is(err, app.ErrPaymentAddress):
		message = a.T("Stripe cannot reach the address of this server: a site open to the Internet is needed.")
	case errors.Is(err, app.ErrPaymentUnavailable):
		status = http.StatusBadGateway
		message = a.T("Stripe did not complete the request. Nothing has changed: try again in a few minutes.")
	default:
		s.serverError(w, r, err)
		return
	}
	// The reply of the provider helps the person who runs the server; it never holds the whole key.
	s.opts.Logger.Warn("payment account not changed", "portfolio", a.Portfolio.Slug, "err", err)
	s.renderPayment(w, r, status, a, "", message)
}
