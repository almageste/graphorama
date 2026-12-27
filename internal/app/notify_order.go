package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// Emails of an order: to the photographer (F-41) and to the buyer (F-42).

// OrderMail is the content of an order email, for its template.
type OrderMail struct {
	Portfolio domain.Portfolio
	Order     domain.Order
	// Items lists the items of the order, with their current photo and product.
	Items []OrderMailItem
	// OrderURL is the page of the order in the admin. The email never contains a link to the print
	// file: that page creates it on click, valid for 15 minutes (S-01), whereas an email can be
	// read hours later or forwarded.
	OrderURL string
	// TrackingURL is the page where the buyer follows the order (F-46).
	TrackingURL string
}

// OrderMailItem is an item of the email.
type OrderMailItem struct {
	OrderItemView
	// PhotoURL is the public page of the photo (empty if it is no longer published).
	PhotoURL string
}

// MailTemplates formats the emails (theme templates, translatable strings).
type MailTemplates interface {
	OrderMail(to domain.OrderRecipient, m OrderMail) (subject, text string, err error)
	SignInMail(m SignInMail) (subject, text string, err error)
	PrintFailedMail(m PrintFailedMail) (subject, text string, err error)
}

// PrintFailedMail tells the photographer that an order could not be sent to the print provider, or
// that it is stopped there (StateProblem).
type PrintFailedMail struct {
	Portfolio domain.Portfolio
	Order     domain.Order
	Problem   PrintProblem
	OrderURL  string
}

// PrintFailed sends this email to the addresses that receive the orders (F-43).
func (uc NotifyOrder) PrintFailed(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, problem PrintProblem, baseURL func(domain.Portfolio) string) error {
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return err
	}
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return err
	}
	e := Email{}
	if e.To, err = uc.adminAddresses(ctx, p); err != nil {
		return err
	}
	if e.Subject, e.Text, err = uc.Templates.PrintFailedMail(PrintFailedMail{Portfolio: p, Order: o, Problem: problem,
		OrderURL: baseURL(p) + "/admin/orders/" + string(o.ID)}); err != nil {
		return err
	}
	return uc.Mailer.Send(ctx, e)
}

// AdminMailNeeded: once an order is at the lab, there is nothing left to do by hand, and its email
// only goes to a notification address set on purpose (F-41).
func AdminMailNeeded(p domain.Portfolio, o domain.Order) bool {
	if p.Settings.NotifyEmail != "" || o.Status == domain.OrderPaid {
		return true
	}
	// The lab ships a limited print to its author, who has to sign it and send it on (F-74).
	return slices.ContainsFunc(o.Items, func(it domain.OrderItem) bool { return it.Edition != nil })
}

// ErrNoRecipient: no address for this recipient (neither a notification address nor a member).
var ErrNoRecipient = errors.New("no email address for this recipient")

// NotifyOrder sends the emails of an order that have not been sent yet, then records them as sent:
// a notification received again sends nothing, but makes up for a failure.
type NotifyOrder struct {
	Mailer     Mailer
	Templates  MailTemplates
	Portfolios PortfolioRepository
	Users      UserRepository
	Orders     OrderRepository
	Photos     PhotoRepository
	Products   ProductRepository
	Clock      Clock
}

// NotifyResult tells, for each recipient, whether the email was sent during this call, and why it
// failed.
type NotifyResult struct {
	Sent   map[domain.OrderRecipient]bool
	Failed map[domain.OrderRecipient]error
}

// notifyClaimTTL: past it, a claim to send is considered interrupted (server stopped while sending)
// and can be taken over.
const notifyClaimTTL = 5 * time.Minute

// Execute sends the missing emails of the order. baseURL gives the public address of a portfolio
// (domain name or PUBLIC_BASE_URL). The errors of both sends are returned together; a successful
// send is recorded even if the other one fails.
func (uc NotifyOrder) Execute(ctx context.Context, pid domain.PortfolioID, id domain.OrderID, baseURL func(domain.Portfolio) string) (NotifyResult, error) {
	res := NotifyResult{Sent: map[domain.OrderRecipient]bool{}, Failed: map[domain.OrderRecipient]error{}}
	o, err := uc.Orders.FindByID(ctx, pid, id)
	if err != nil {
		return res, err
	}
	p, err := uc.Portfolios.FindByID(ctx, pid)
	if err != nil {
		return res, err
	}
	base := baseURL(p)
	m := OrderMail{Portfolio: p, Order: o, OrderURL: base + "/admin/orders/" + string(o.ID), TrackingURL: base + TrackingPath(o)}
	for _, it := range orderView(ctx, uc.Photos, uc.Products, pid, o, map[domain.PhotoID]domain.Photo{}, map[domain.ProductID]domain.Product{}).Items {
		mi := OrderMailItem{OrderItemView: it}
		if it.Photo.Status == domain.PhotoPublished {
			mi.PhotoURL = base + "/photos/" + it.Photo.Slug
		}
		m.Items = append(m.Items, mi)
	}
	var errs []error
	for _, to := range []domain.OrderRecipient{domain.RecipientAdmin, domain.RecipientCustomer} {
		if o.NotifiedAt(to) != nil || (to == domain.RecipientAdmin && !AdminMailNeeded(p, o)) {
			continue
		}
		// Claim before sending: a notification received at the same time (provider retry, double
		// click in the admin) does not send the email a second time (S-06).
		now := uc.Clock.Now()
		claimed, err := uc.Orders.ClaimNotification(ctx, pid, o.ID, to, now, now.Add(-notifyClaimTTL))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !claimed {
			continue
		}
		sent, err := uc.send(ctx, to, m)
		if err != nil || !sent {
			// Failure or log only: the email still has to be sent, by another notification or from
			// the order page.
			if rerr := uc.Orders.ReleaseNotification(context.WithoutCancel(ctx), pid, o.ID, to); rerr != nil {
				errs = append(errs, rerr)
			}
		}
		if err != nil {
			res.Failed[to] = err
			errs = append(errs, fmt.Errorf("email %s of order %s: %w", to, o.Reference(), err))
			continue
		}
		if !sent {
			continue
		}
		if err := uc.Orders.MarkNotified(ctx, pid, o.ID, to, uc.Clock.Now()); err != nil {
			errs = append(errs, err)
			continue
		}
		res.Sent[to] = true
	}
	return res, errors.Join(errs...)
}

// send sends an email; false if the Mailer does not deliver (log only).
func (uc NotifyOrder) send(ctx context.Context, to domain.OrderRecipient, m OrderMail) (bool, error) {
	e := Email{}
	switch to {
	case domain.RecipientAdmin:
		addrs, err := uc.adminAddresses(ctx, m.Portfolio)
		if err != nil {
			return false, err
		}
		e.To = addrs
		// “Reply” writes to the buyer, if their address is usable: otherwise the photographer's
		// email is sent anyway, without Reply-To.
		if addr, err := domain.NormalizeEmail(m.Order.CustomerEmail); err == nil && CheckEmail(Email{To: []string{addr}, Subject: "x"}) == nil {
			e.ReplyTo = addr
		}
	case domain.RecipientCustomer:
		addr, err := domain.NormalizeEmail(m.Order.CustomerEmail)
		if err != nil {
			return false, fmt.Errorf("%w: buyer address %s refused", ErrNoRecipient, MaskEmail(m.Order.CustomerEmail))
		}
		e.To = []string{addr}
		// “Reply” writes to the photographer, at the notification address only: the address of an
		// account is its sign-in identifier, not to be given to buyers.
		e.ReplyTo = m.Portfolio.Settings.NotifyEmail
	}
	var err error
	if e.Subject, e.Text, err = uc.Templates.OrderMail(to, m); err != nil {
		return false, err
	}
	if err := uc.Mailer.Send(ctx, e); err != nil {
		return false, err
	}
	return uc.Mailer.Delivers(), nil
}

// adminAddresses: the notification address of the portfolio (F-34), otherwise its members.
func (uc NotifyOrder) adminAddresses(ctx context.Context, p domain.Portfolio) ([]string, error) {
	return adminAddresses(ctx, uc.Users, p)
}

func adminAddresses(ctx context.Context, users UserRepository, p domain.Portfolio) ([]string, error) {
	if p.Settings.NotifyEmail != "" {
		return []string{p.Settings.NotifyEmail}, nil
	}
	members, err := users.ListMembers(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, u := range members {
		if len(out) < 5 {
			out = append(out, u.Email)
		}
	}
	if len(out) == 0 {
		return nil, ErrNoRecipient
	}
	return out, nil
}

// MaskEmail masks an address for the log (“c***@example.com”): a buyer's address is personal data,
// and the log only needs to tell them apart.
func MaskEmail(addr string) string {
	at := strings.LastIndexByte(addr, '@')
	if at < 1 {
		return "***"
	}
	r := []rune(addr[:at])
	return string(r[0]) + "***" + addr[at:]
}
