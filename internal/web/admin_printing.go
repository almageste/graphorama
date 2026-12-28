package web

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Automatic printing (F-43): account of the print provider, and its follow-up on the page of an
// order.

// AdminPrinting groups the use cases of the “Printing” page.
type AdminPrinting struct {
	Manage  app.ManagePrintAccount
	Confirm app.ConfirmPassword
}

// PrintingView is the model of the page.
type PrintingView struct {
	Connected, Unreadable, Draft, CanStore bool
	KeyHint, Since, Email                  string
	// WebhookURL is the address to copy at the provider; WebhookSecret is only filled on request.
	WebhookURL, WebhookSecret string
}

func (s *server) registerAdminPrinting(admin *http.ServeMux) {
	if s.opts.Admin.Printing == nil {
		return
	}
	admin.HandleFunc("GET /admin/printing", s.withAdmin(s.adminPrinting))
	admin.HandleFunc("POST /admin/printing", s.withAdmin(s.adminPrintingConnect))
	admin.HandleFunc("POST /admin/printing/mode", s.withAdmin(s.adminPrintingMode))
	admin.HandleFunc("POST /admin/printing/secret", s.withAdmin(s.adminPrintingSecret))
	admin.HandleFunc("POST /admin/printing/disconnect", s.withAdmin(s.adminPrintingDisconnect))
}

func (s *server) renderPrinting(w http.ResponseWriter, r *http.Request, status int, a adminRequest, notice, message, secret string) {
	st, err := s.opts.Admin.Printing.Manage.State(r.Context(), a.Portfolio.ID)
	if err != nil {
		s.serverError(w, r, err)
		return
	}
	v := PrintingView{CanStore: st.CanStore, Unreadable: st.Unreadable, Email: a.Identity.User.Email}
	if acc := st.Account; acc != nil {
		v.Connected, v.Draft, v.KeyHint, v.Since = true, acc.Draft, acc.KeyHint, a.Date(acc.CreatedAt)
		if s.opts.PrintWebhook != nil {
			v.WebhookURL, v.WebhookSecret = s.baseURL(a.Portfolio)+s.opts.PrintWebhook.Path+"/"+string(a.Portfolio.ID), secret
		}
	}
	data := s.adminPage(a, a.T("Printing"), "printing", v)
	data.Notice, data.Error = notice, message
	s.renderAdmin(w, r, status, "printing", data)
}

func (s *server) adminPrinting(w http.ResponseWriter, r *http.Request, a adminRequest) {
	notice := ""
	switch r.URL.Query().Get("ok") {
	case "connected":
		notice = a.T("Gelato account connected. If a webhook already exists at Gelato, check that it still holds the address and the secret of this page.")
	case "mode":
		notice = a.T("Setting saved. It applies to the next orders.")
	case "disconnected":
		notice = a.T("Gelato account disconnected. The key is erased from this server.")
	}
	s.renderPrinting(w, r, http.StatusOK, a, notice, "", "")
}

func (s *server) adminPrintingConnect(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p := s.opts.Admin.Printing
	err := p.Confirm.Execute(r.Context(), a.Identity, r.PostFormValue("password"))
	if err == nil {
		err = p.Manage.Connect(r.Context(), a.Portfolio.ID, r.PostFormValue("key"))
	}
	s.printingDone(w, r, a, err, "connected")
}

func (s *server) adminPrintingMode(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p := s.opts.Admin.Printing
	// Printing without intervention spends money: the password is asked, like for the key.
	draft := r.PostFormValue("mode") != "order"
	var err error
	if !draft {
		err = p.Confirm.Execute(r.Context(), a.Identity, r.PostFormValue("password"))
	}
	if err == nil {
		err = p.Manage.SetDraft(r.Context(), a.Portfolio.ID, draft)
	}
	s.printingDone(w, r, a, err, "mode")
}

// adminPrintingSecret shows the signing secret of the notifications, to be copied at the provider.
func (s *server) adminPrintingSecret(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p := s.opts.Admin.Printing
	secret := ""
	err := p.Confirm.Execute(r.Context(), a.Identity, r.PostFormValue("password"))
	if err == nil {
		secret, err = p.Manage.WebhookSecret(r.Context(), a.Portfolio.ID)
	}
	if err != nil {
		s.printingDone(w, r, a, err, "")
		return
	}
	s.renderPrinting(w, r, http.StatusOK, a, "", "", secret)
}

func (s *server) adminPrintingDisconnect(w http.ResponseWriter, r *http.Request, a adminRequest) {
	p := s.opts.Admin.Printing
	err := p.Confirm.Execute(r.Context(), a.Identity, r.PostFormValue("password"))
	if err == nil {
		err = p.Manage.Disconnect(r.Context(), a.Portfolio.ID)
	}
	s.printingDone(w, r, a, err, "disconnected")
}

func (s *server) printingDone(w http.ResponseWriter, r *http.Request, a adminRequest, err error, done string) {
	if err == nil || errors.Is(err, app.ErrNoPrintAccount) { // disconnected in another tab
		if err == nil {
			s.opts.Logger.Info("print account "+done, "portfolio", a.Portfolio.Slug, "user", string(a.Identity.User.ID))
			s.redirect(w, r, "/admin/printing?ok="+done, http.StatusSeeOther)
			return
		}
		s.redirect(w, r, "/admin/printing", http.StatusSeeOther)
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
		message = a.T("This server cannot keep a Gelato key yet: the person who runs it must first set SECRETS_KEY.")
	case errors.Is(err, app.ErrPrintKey):
		message = a.T("Gelato does not accept this key. Copy it in full from the Developer section of your Gelato account.")
	case errors.Is(err, app.ErrPrintUnavailable), errors.Is(err, app.ErrPrintRefused):
		status = http.StatusBadGateway
		message = a.T("Gelato does not answer: nothing has changed. Try again in a few minutes.")
	default:
		s.serverError(w, r, err)
		return
	}
	s.opts.Logger.Warn("print account not changed", "portfolio", a.Portfolio.Slug, "err", err)
	s.renderPrinting(w, r, status, a, "", message, "")
}

// OrderPrint is the automatic printing on the page of an order.
type OrderPrint struct {
	State, Chip, Ref, Problem string
	// Country is where the books of the order would be printed (F-77); empty: no book.
	Country string
	// ArtistID and Artist name the author who receives a limited print to sign (F-74); empty: the buyer.
	// NoAddress: they have no delivery address yet.
	ArtistID, Artist string
	NoAddress        bool
	// BadAddress: the lab refused their delivery address.
	BadAddress          bool
	CanSend, CanConfirm bool
	// CanRefresh: its state can be read at the provider.
	CanRefresh bool
	// TestPayment: nobody paid for real.
	TestPayment bool
	// Address is the form to correct a refused address.
	Address   *AddressForm
	Shipments []ShipmentView
}

// AddressForm is a delivery address to correct.
type AddressForm struct {
	Name, Line1, Line2, PostalCode, City, Country string
}

// ShipmentView is a parcel.
type ShipmentView struct {
	Carrier, Code, URL string
}

// printStates gives the label (message key) and the chip of each state.
var printStates = map[domain.PrintState][2]string{
	domain.PrintPending: {msg("Not sent"), "pending"}, domain.PrintDraft: {msg("Draft to confirm"), "pending"},
	domain.PrintReceived: {msg("Received"), "hidden"}, domain.PrintOnHold: {msg("On hold at Gelato"), "pending"},
	domain.PrintInProduction: {msg("In production"), "hidden"}, domain.PrintShipped: {msg("Shipped"), "published"},
	domain.PrintDelivered: {msg("Delivered"), "published"}, domain.PrintReturned: {msg("Returned to the sender"), "pending"},
	domain.PrintCancelled: {msg("Cancelled"), "draft"}, domain.PrintFailed: {msg("Failed at Gelato"), "pending"},
}

// addressFields are message keys.
var addressFields = map[string]string{
	"name": msg("the name (a first name and a last name, 25 characters each)"), "line1": msg("the address (35 characters per line)"),
	"line2": msg("the second line of the address (35 characters)"), "postal_code": msg("the postcode"), "city": msg("the city (30 characters)"),
	"country": msg("the country"), "email": msg("the email address"),
}

// stateProblems are message keys.
var stateProblems = map[domain.PrintState]string{
	domain.PrintOnHold:    msg("Gelato waits for you: check your payment method and the order in your Gelato account."),
	domain.PrintFailed:    msg("Gelato could not print this order. Look at the reason in your Gelato account, then have it printed again there or by hand."),
	domain.PrintReturned:  msg("The parcel went back to the sender. Get in touch with the buyer."),
	domain.PrintCancelled: msg("The order was cancelled at Gelato: nothing will be printed. Have it printed by hand, or cancel it here and refund the buyer."),
}

// countryNames are message keys, for the countries where a lab may print a book.
var countryNames = map[string]string{
	"AT": msg("Austria"), "BE": msg("Belgium"), "CH": msg("Switzerland"), "CZ": msg("the Czech Republic"), "DE": msg("Germany"),
	"DK": msg("Denmark"), "ES": msg("Spain"), "FR": msg("France"), "GB": msg("the United Kingdom"), "IT": msg("Italy"),
	"NL": msg("the Netherlands"), "NO": msg("Norway"), "PL": msg("Poland"), "PT": msg("Portugal"), "SE": msg("Sweden"), "US": msg("the United States"),
}

// countryName names a country; one that is not in the list keeps its code.
func countryName(tr *translator, code string) string {
	if name, ok := countryNames[code]; ok {
		return tr.T(name)
	}
	return code
}

// printProblemText explains why an order could not be sent, or why it is stopped.
func printProblemText(tr *translator, p app.PrintProblem) string {
	switch p.Kind() {
	case "":
		return ""
	case "unstopped":
		return tr.T("This order is cancelled here, but Gelato may still print it. Cancel it in the Gelato account it was sent to.")
	case "account":
		return tr.T("An earlier sending was left without a reply, with another Gelato key. Look for this order in the account of that key: if it is not there, try again.")
	case "state":
		return tr.T(stateProblems[domain.PrintState(p.Fields()[0])])
	case "address":
		text := tr.T("Gelato cannot take this delivery address. To correct:")
		for i, f := range p.Fields() {
			if i > 0 {
				text += ","
			}
			text += " " + tr.T(addressFields[f])
		}
		return text + "."
	case "country":
		return tr.T("Gelato would not print the book of this order in France. Country: %s. The order waits as a draft: print it all the same, or cancel it.", countryName(tr, p.Fields()[0]))
	case "author":
		return tr.T("The author of this photo has no delivery address, to receive the print and sign it. Add it in Artists, then try again.")
	case "file":
		return tr.T("A photo or a book of this order has no print file.")
	case "product":
		return tr.T("A product of this order has no lab reference, or Gelato does not know it. Correct it in Products, or on the page of the book.")
	case "key":
		return tr.T("Gelato refuses the key of this site. Enter it again in Printing.")
	case "refused":
		return tr.T("Gelato refused the order. Check the lab reference of the products and the delivery country.")
	}
	return tr.T("Gelato did not answer, or this server had a passing problem.")
}

func orderPrints(tr *translator, o domain.Order, v app.PrintView) []OrderPrint {
	var out []OrderPrint
	for _, p := range v.Parts {
		if p.Record != nil || (p.Items > 0 && v.Connected && o.Status == domain.OrderPaid) {
			out = append(out, orderPrint(tr, o, v.Connected, p))
		}
	}
	return out
}

func orderPrint(tr *translator, o domain.Order, connected bool, v app.PrintPart) OrderPrint {
	rec := app.PrintRecord{State: domain.PrintPending}
	if v.Record != nil {
		rec = *v.Record
	}
	out := OrderPrint{State: tr.T(printStates[rec.State][0]), Chip: printStates[rec.State][1], Ref: rec.Ref, Problem: printProblemText(tr, rec.Problem)}
	if rec.Country != "" {
		out.Country = countryName(tr, rec.Country)
	}
	if v.Artist != nil {
		out.ArtistID, out.Artist, out.NoAddress = string(v.Artist.ID), v.Artist.Name, v.Artist.Address.Line1 == ""
		out.BadAddress = rec.Problem.Kind() == "address"
	}
	switch {
	case out.Problem != "":
	case o.Status != domain.OrderCancelled:
		out.Problem = printProblemText(tr, app.StateProblem(rec.State))
	case rec.State == domain.PrintDraft || rec.State.Underway():
		out.Problem = printProblemText(tr, "unstopped")
	}
	if v.Artist != nil && out.Problem != "" && rec.State == domain.PrintReturned {
		out.Problem = tr.T("The parcel went back to the sender. Check the address of the author.")
	}
	for _, x := range rec.Shipments {
		out.Shipments = append(out.Shipments, shipmentView(tr, x))
	}
	if v.Sending {
		out.State = tr.T("Being sent")
		return out
	}
	out.CanSend = o.Status == domain.OrderPaid && connected && rec.Ref == "" && rec.State == domain.PrintPending && v.Items > 0
	out.CanRefresh = connected && rec.Ref != ""
	out.CanConfirm = (o.Status == domain.OrderPaid || o.Status == domain.OrderSentToLab) && connected && rec.State == domain.PrintDraft
	out.TestPayment = o.Test && (out.CanConfirm || out.CanSend)
	if out.CanSend && v.Artist == nil && rec.Problem.Kind() == "address" {
		a := o.Shipping
		out.Address = &AddressForm{Name: a.Name, Line1: a.Line1, Line2: a.Line2, PostalCode: a.PostalCode, City: a.City, Country: a.Country}
		if a.Name == "" {
			out.Address.Name = o.CustomerName
		}
	}
	return out
}

// adminOrderPrint sends the order to the print provider, after a correction of the address if there
// is one, or confirms its draft.
func (s *server) adminOrderPrint(w http.ResponseWriter, r *http.Request, a adminRequest) {
	ctx, pid, id := r.Context(), a.Portfolio.ID, domain.OrderID(r.PathValue("id"))
	artist := domain.ArtistID(r.PostFormValue("artist")) // empty: the parcel of the buyer
	var err error
	if do := r.PostFormValue("do"); do == "refresh" {
		// No email: the photographer is looking at the result.
		if _, err = s.opts.PrintOrder.Refresh(ctx, pid, id, artist); err == nil {
			s.redirect(w, r, "/admin/orders/"+string(id)+"?ok=print-state", http.StatusSeeOther)
			return
		}
	} else if do == "confirm" {
		err = s.opts.PrintOrder.Confirm(ctx, pid, id, artist, s.baseURL)
	} else {
		if r.PostFormValue("address") != "" {
			err = s.opts.PrintOrder.CorrectAddress(ctx, pid, id, domain.Address{Name: r.PostFormValue("name"), Line1: r.PostFormValue("line1"),
				Line2: r.PostFormValue("line2"), PostalCode: r.PostFormValue("postal_code"), City: r.PostFormValue("city"), Country: r.PostFormValue("country")})
		}
		var rec *app.PrintRecord
		if err == nil {
			if rec, _, err = s.opts.PrintOrder.Execute(ctx, pid, id, s.baseURL); err == nil && rec == nil {
				err = app.ErrOrderChanged // already sent, or a sending is in progress
			}
		}
		if err != nil && rec != nil {
			s.opts.Logger.ErrorContext(ctx, "order not sent to the print provider", "order", string(id), "err", err)
			s.redirect(w, r, "/admin/orders/"+string(id)+"?error=print", http.StatusSeeOther)
			return
		}
	}
	back := "/admin/orders/" + string(id)
	switch {
	case err == nil:
		s.redirect(w, r, back+"?ok=print", http.StatusSeeOther)
	case errors.Is(err, app.ErrOrderChanged), errors.Is(err, app.ErrNoPrintRecord):
		s.redirect(w, r, back+"?error=changed", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintAddress):
		s.redirect(w, r, back+"?error=address", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintOtherAccount), errors.Is(err, app.ErrPrintJobNotFound):
		s.redirect(w, r, back+"?error=print-account", http.StatusSeeOther)
	case errors.Is(err, app.ErrNoPrintFile):
		s.redirect(w, r, back+"?error=file", http.StatusSeeOther)
	case errors.Is(err, app.ErrPrintUnavailable), errors.Is(err, app.ErrPrintKey), errors.Is(err, app.ErrPrintRefused),
		errors.Is(err, app.ErrNoPrintAccount):
		s.opts.Logger.ErrorContext(ctx, "print provider", "order", string(id), "err", err)
		s.redirect(w, r, back+"?error=print-unavailable", http.StatusSeeOther)
	default:
		s.orderError(w, r, a, err)
	}
}
