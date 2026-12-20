# Web administration

[Français](fr/admin.md)

The administration lives at the `/admin` address of the site. It asks for an email address, a
password, then the 6-digit code of an authenticator app (Aegis, FreeOTP, Google Authenticator,
1Password…).

## Create an account

Accounts are created from the machine that can reach the database (`DATABASE_URL` variable):

```sh
graphorama-server user create lou@example.com
```

The command shows, **only once**:

- a randomly drawn password (24 characters), to change in "My account" after the first sign-in;
- the TOTP secret, to enter in the authenticator app ("enter a key");
- an `otpauth://` link, which most apps can open directly.

Options: `-portfolio <slug>` for a portfolio other than the first, `-role instance_admin`,
`-password-stdin` to choose the password (at least 12 characters) instead of drawing one. If the
address already has an account, it is simply added to the portfolio.

## Lost phone, forgotten password

```sh
graphorama-server user reset lou@example.com
```

draws a new password and a new TOTP secret, and closes every session of the account.
`user list` lists the accounts of a portfolio, `user delete <email>` deletes one.

## Settings, appearance and tokens

- **Settings**: name of the site, tagline, language, host names (the first one is the main
  address; the one you are signed in through cannot be removed), About and Contact pages in
  Markdown, watermark of the next published photos, address for order notifications.
- **Appearance**: layout of the galleries and of the photo page, adjustable colors and fonts of
  the theme, sanitized custom CSS, choice among the installed themes. See [themes.md](themes.md).
- **Tokens**: one token per computer that publishes with the `graphorama` command, with an expiry
  date. The token is shown only once; the list shows when it was last used.

### Language

*Settings > Language* sets English or French for the gallery, the administration and the emails of
the portfolio. French applies until a language is chosen. Your own texts (titles, captions, pages)
are not translated. Visitors may keep the previous language for up to a minute, the time a page
stays in the browser cache.

## Security

- Passwords hashed with Argon2id (19 MiB, 2 passes), never stored in clear text.
- Mandatory TOTP code; a code works only once.
- After 5 failures in 15 minutes for an address, or 20 from the same machine, sign-in is refused
  for 15 minutes, even with the right password. Behind a proxy (Caddy,
  nginx), set `BEHIND_PROXY=true` to count per visitor.
- Session of 12 hours at most, closed after 2 hours of inactivity, tied to the portfolio of the
  site address. `HttpOnly`, `Secure`, `SameSite=Lax` cookie (`__Host-` prefix over https).
- Each form carries a token of its own session, and any request coming from another site is
  refused (`Sec-Fetch-Site` and `Origin` headers).
- Changing the password closes the other sessions of the account.

The TOTP secret is stored in clear text in the database (it has to be read back to check a code):
protect the database backups as you would passwords.
