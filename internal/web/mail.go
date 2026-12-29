package web

import (
	"bytes"
	"fmt"
	"io/fs"
	"strings"
	"text/template"

	"github.com/almageste/graphorama/internal/app"
	"github.com/almageste/graphorama/internal/domain"
)

// Templates of the emails: orders (F-41, F-42) and sign-in (S-03): templates/mail/ of the theme, in plain text. The
// strings stay in the theme, like those of the pages.

// MailTemplates formats the emails from the theme.
type MailTemplates struct {
	orders      map[mailKey]*template.Template
	signIn      map[domain.Locale]*template.Template
	printFailed map[domain.Locale]*template.Template
	printState  map[domain.Locale]*template.Template
	translators map[domain.Locale]*translator
}

// mailKey picks a template: each language has its own files, order-admin.fr.txt and so on.
type mailKey struct {
	to     domain.OrderRecipient
	locale domain.Locale
}

var _ app.MailTemplates = (*MailTemplates)(nil)

// NewMailTemplates reads the email templates of the theme.
func NewMailTemplates(theme fs.FS) (*MailTemplates, error) {
	translators, err := loadTranslators(theme, nil)
	if err != nil {
		return nil, err
	}
	m := &MailTemplates{orders: map[mailKey]*template.Template{}, signIn: map[domain.Locale]*template.Template{},
		printFailed: map[domain.Locale]*template.Template{}, printState: map[domain.Locale]*template.Template{}, translators: translators}
	parse := func(name string) (*template.Template, error) {
		t, err := template.ParseFS(theme, "templates/mail/"+name)
		if err != nil {
			return nil, fmt.Errorf("email template %s: %w", name, err)
		}
		if t.Lookup("subject") == nil || t.Lookup("body") == nil {
			return nil, fmt.Errorf("email template %s: \"subject\" and \"body\" blocks expected", name)
		}
		return t, nil
	}
	for _, locale := range domain.Locales {
		if m.signIn[locale], err = parse("sign-in." + string(locale) + ".txt"); err != nil {
			return nil, err
		}
		if m.printState[locale], err = parse("print-state." + string(locale) + ".txt"); err != nil {
			return nil, err
		}
		if m.printFailed[locale], err = parse("print-failed." + string(locale) + ".txt"); err != nil {
			return nil, err
		}
		for to, prefix := range map[domain.OrderRecipient]string{domain.RecipientAdmin: "order-admin", domain.RecipientCustomer: "order-customer"} {
			if m.orders[mailKey{to, locale}], err = parse(prefix + "." + string(locale) + ".txt"); err != nil {
				return nil, err
			}
		}
	}
	return m, nil
}

// OrderMailView is what the templates receive: texts already formatted.
type OrderMailView struct {
	PortfolioName, Reference, Date string
	Items                          []OrderMailItemView
	// Summary sums up the order for the subject: “‘Title’, Format” for a single item, “3 items”
	// otherwise.
	Summary string
	// Short: “‘Title’” for a single item, “3 items” otherwise.
	Short string
	Total string
	// Shipping is the part of Total paid for shipping; empty: none.
	Shipping                    string
	CustomerName, CustomerEmail string
	Address                     []string
	// OrderURL is the page of the admin, never given to the buyer; TrackingURL is theirs.
	OrderURL, TrackingURL string
	// AtLab: automatic printing takes care of the order.
	AtLab bool
	// CanReply: a reply to the email reaches the photographer (notification address).
	CanReply bool
	// Refund: at least one limited print has no number.
	Refund bool
	// HasBook: at least one item is a book.
	HasBook bool
}

// OrderMailItemView is an item of the email.
type OrderMailItemView struct {
	PhotoTitle, PhotoURL, Product, LabRef string
	Quantity, Unit                        string
	// Book: the item is a book, not a print.
	Book bool
	// Edition is the number of a limited print; Refund: sold out in the meantime, no print left.
	Edition string
	Refund  bool
}

func (m *MailTemplates) OrderMail(to domain.OrderRecipient, d app.OrderMail) (string, string, error) {
	tr := m.translator(d.Portfolio)
	t, ok := m.orders[mailKey{to, tr.locale}]
	if !ok {
		return "", "", fmt.Errorf("unknown recipient %q", to)
	}
	o := d.Order
	v := OrderMailView{
		PortfolioName: d.Portfolio.Name, Reference: o.Reference(), Date: tr.Date(o.CreatedAt.In(adminZone)),
		Total:        mailPrice(tr, o.AmountCents, o.Currency),
		CustomerName: oneLine(o.CustomerName), CustomerEmail: oneLine(o.CustomerEmail), AtLab: o.Status == domain.OrderSentToLab,
		CanReply: d.Portfolio.Settings.NotifyEmail != "",
	}
	if o.ShippingCents > 0 {
		v.Shipping = mailPrice(tr, o.ShippingCents, o.Currency)
	}
	if to == domain.RecipientAdmin {
		v.OrderURL = d.OrderURL
	} else {
		v.TrackingURL = d.TrackingURL
	}
	for _, it := range d.Items {
		item := OrderMailItemView{PhotoTitle: oneLine(it.PhotoTitle), PhotoURL: it.PhotoURL, Product: oneLine(it.ProductLabel),
			LabRef: oneLine(it.Product.ProviderRef), Quantity: copies(tr, it.Quantity), Unit: mailPrice(tr, it.UnitAmountCents, o.Currency)}
		item.Book = it.PhotoID == ""
		v.HasBook = v.HasBook || item.Book
		if e := it.Edition; e != nil {
			if item.Refund = e.Number == 0; !item.Refund {
				item.Edition = tr.T("no. %d of %d", e.Number, e.Size)
			}
			v.Refund = v.Refund || item.Refund
		}
		if item.PhotoTitle == "" {
			item.PhotoTitle = tr.T("untitled photo")
		}
		v.Items = append(v.Items, item)
	}
	switch len(v.Items) {
	case 0:
	case 1:
		v.Short = tr.T("“%s”", v.Items[0].PhotoTitle)
		v.Summary = v.Short + ", " + v.Items[0].Product
	default:
		v.Summary = tr.N("%d item|%d items", len(v.Items))
		v.Short = v.Summary
	}
	a := o.Shipping
	for _, line := range []string{a.Name, a.Line1, a.Line2, strings.TrimSpace(a.PostalCode + " " + a.City), a.Country} {
		if line = oneLine(line); line != "" {
			v.Address = append(v.Address, line)
		}
	}
	return renderMail(t, v)
}

// SignInMailView is what the sign-in templates receive.
type SignInMailView struct {
	PortfolioName, Date, Client, AccountURL string
	Rescue                                  bool
}

func (m *MailTemplates) SignInMail(d app.SignInMail) (string, string, error) {
	tr := m.translator(d.Portfolio)
	return renderMail(m.signIn[tr.locale], SignInMailView{PortfolioName: d.Portfolio.Name, Date: tr.Time(d.At),
		Client: oneLine(d.Client), AccountURL: d.AccountURL, Rescue: d.Rescue})
}

// PrintFailedMailView is what the print failure templates receive.
type PrintFailedMailView struct {
	PortfolioName, Reference, Reason, OrderURL string
}

func (m *MailTemplates) PrintFailedMail(d app.PrintFailedMail) (string, string, error) {
	tr := m.translator(d.Portfolio)
	templates := m.printFailed
	if k := d.Problem.Kind(); k == "state" || k == "unstopped" {
		templates = m.printState // accepted by the lab, then stopped
	}
	return renderMail(templates[tr.locale], PrintFailedMailView{PortfolioName: d.Portfolio.Name, Reference: d.Order.Reference(),
		Reason: printProblemText(tr, d.Problem), OrderURL: d.OrderURL})
}

func (m *MailTemplates) translator(p domain.Portfolio) *translator {
	if tr, ok := m.translators[p.Settings.Locale]; ok {
		return tr
	}
	return m.translators[domain.DefaultLocale]
}

func renderMail(t *template.Template, v any) (string, string, error) {
	var subject, body bytes.Buffer
	if err := t.ExecuteTemplate(&subject, "subject", v); err != nil {
		return "", "", err
	}
	if err := t.ExecuteTemplate(&body, "body", v); err != nil {
		return "", "", err
	}
	return oneLine(subject.String()), strings.TrimLeft(body.String(), "\n"), nil
}

// oneLine replaces the line breaks and control characters of a value coming from the buyer or the
// catalog: it cannot add a misleading line to the email.
func oneLine(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == 0x2028 || r == 0x2029 {
			return ' '
		}
		return r
	}, s)), " ")
}

// mailPrice: plain text price (ordinary space, no no-break space).
func mailPrice(tr *translator, cents int, currency string) string {
	return strings.ReplaceAll(tr.Price(cents, currency), "\u00a0", " ")
}
