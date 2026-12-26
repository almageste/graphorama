package app

import (
	"context"
	"time"

	"github.com/almageste/graphorama/internal/domain"
)

// SignInMail is the content of the email sent after a sign-in to the admin (S-03).
type SignInMail struct {
	Portfolio domain.Portfolio
	At        time.Time
	// Client is the address of the machine; may be empty.
	Client string
	// Rescue: the rescue code was used instead of the authenticator app.
	Rescue bool
	// AccountURL is the page where the password is changed.
	AccountURL string
}

// NotifySignIn warns the owner of an account that it has just been used to sign in, at the address of
// the account: someone who holds a stolen password and code would otherwise go unnoticed.
type NotifySignIn struct {
	Mailer    Mailer
	Templates MailTemplates
	Users     UserRepository
	Clock     Clock
}

// Execute sends nothing if no mail server is configured.
func (uc NotifySignIn) Execute(ctx context.Context, p domain.Portfolio, id domain.UserID, client string, rescue bool, baseURL string) error {
	if !uc.Mailer.Delivers() {
		return nil
	}
	u, err := uc.Users.FindByID(ctx, id)
	if err != nil {
		return err
	}
	subject, text, err := uc.Templates.SignInMail(SignInMail{Portfolio: p, At: uc.Clock.Now(), Client: client, Rescue: rescue,
		AccountURL: baseURL + "/admin/account"})
	if err != nil {
		return err
	}
	return uc.Mailer.Send(ctx, Email{To: []string{u.Email}, Subject: subject, Text: text})
}
