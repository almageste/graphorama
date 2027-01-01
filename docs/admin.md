# Web administration

[Français](fr/admin.md)

The administration lives at the `/admin` address of the site. It asks for an email address, a
password, then the 6-digit code of an authenticator app (Aegis, FreeOTP, Google Authenticator,
1Password…).

## First installation

`init` creates the first site and the first account, an instance admin. It shows the password and a
QR code to scan with the authenticator app, **only once**. Run again, it changes nothing.

```sh
graphorama-server init -name "Lou Martin · Photographs" -email lou@example.com -language en -hostname lou.example.com
```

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
address already has an account, it is simply added to the portfolio; without `-role`, it keeps the
role it had.

## Artists

*Artists* in the menu lists the authors of the photos. Without an artist, the site shows no author.
The first one you add is the default author: their name appears on the page of every photo that
names nobody. On a site shared by several photographers, add the others, then choose the author on
the page of each photo in the administration. A series can mix the photos of several artists.

The delivery address is optional and never public. Payments all go to the Stripe account of the
site: sharing them between the artists is up to you.

## Upload photos

*Upload* in the menu: drop a batch of photos, give each a title, choose the series, the tags and
the visibility for the batch, then *Publish*. There is no tool to install.

The browser prepares everything before sending: the shooting data (camera, lens, exposure, date),
three reduced sizes, the watermark, the removal of the metadata. The original stays on your
computer and the GPS position is never sent. If you tick products, a print file in full definition
without metadata is also sent, to the private storage.

- JPEG in full definition is the safe choice. PNG and WebP work everywhere; HEIC only where the
  browser can read it (Safari). Colors are converted to sRGB.
- Keep the page open until the end. A photo that failed can be sent again with the same button.
- A photo already on the site is recognized and left as it is, even if its file has another name.
- The archiving of originals is only available from the [command line](cli.md).

If the images are stored in S3 buckets, the browser writes to them directly: both buckets must
accept `PUT` requests from the address of each site (CORS), with the `content-type` and
`cache-control` headers. For example:

```sh
aws s3api put-bucket-cors --bucket my-web-bucket --cors-configuration '{"CORSRules": [{
  "AllowedOrigins": ["https://photos.example.com"], "AllowedMethods": ["PUT"],
  "AllowedHeaders": ["content-type", "cache-control"], "MaxAgeSeconds": 3600}]}'
```

The files wait under `uploads/` until the photo is published, then they are moved out and deleted from
there. An upload given up halfway leaves its files behind: a rule on both buckets deletes them after a day.

```sh
aws s3api put-bucket-lifecycle-configuration --bucket my-web-bucket --lifecycle-configuration '{"Rules": [{
  "ID": "unpublished-uploads", "Status": "Enabled", "Filter": {"Prefix": "uploads/"}, "Expiration": {"Days": 1}}]}'
```

The page of a photo sent by the `graphorama` command also tells where its original is, on which disk and in which folder: see [Find where the originals are](cli.md#find-where-the-originals-are). Nobody else sees it.

## Photo books

*Books* in the menu holds your photo books. You lay out a book in your own software; its page here
holds what visitors see and what the printer needs.

1. Create the book: title, text, format ("Hardcover, 21 × 28 cm, 60 pages") and price. It stays hidden.
2. Add up to 12 pictures: the cover first, then a few pages. The browser reduces and watermarks them
   like photos.
3. Add the PDF, 1 GB at most. The site checks that it opens and counts its pages. Prefer PDF/X-4, without a
   password. It goes to the private storage: visitors never see it, and you can download it again from this page.
4. Choose who prints it: you, or [Gelato](sales.md#photo-books).
5. Link it to a series, if it tells one: the page of the series then shows the book and leads to its
   purchase. A series can have several books, for example a softcover and a hardcover.
6. Tick *Show the book on the site*, then *For sale*, and save. *Books* appears in the menu of the site as
   soon as one book is shown. A book that is not for sale shows no price. See [how a book is sold](sales.md#photo-books).

With S3 buckets, the PDF needs the same CORS rule as the print files, on the private bucket.

## Tags suggested by AI

This is an option, set on the server. Without it, the upload page suggests no tag and sends nothing
to any AI.

With it, the upload page shows a *Suggest tags with AI* box, ticked by default. Once a photo is
online, the AI suggests 3 to 10 tags, reusing yours whenever they fit. They wait for you in
*Suggestions* and on the page of the photo: **no suggested tag is published before you approve it**.

- The AI receives a 1,200 px copy without metadata: never the original, the print file nor the
  position.
- If the AI is down or too slow, the photo is online all the same, without suggestions.
- Keep the page open until the last suggestion arrives.

To turn it on, add the key of an AI service to the settings of the server
([where to set them](maintain.md#optional-settings)):

```sh
GRAPHORAMA_AI_KEY=…
```

The default service is Scaleway Generative APIs, hosted in France and paid by use. Its key only needs the
permission `GenerativeApisModelAccess`. If you limit the key to one Scaleway project, which is safer, also
add the address of that project, otherwise the key is refused (error 403):

```sh
GRAPHORAMA_AI_URL=https://api.scaleway.ai/<project ID>/v1
```

Another
OpenAI-compatible service goes in `GRAPHORAMA_AI_URL` and `GRAPHORAMA_AI_MODEL`. A model installed
on the same machine, such as Ollama, needs no key and sends nothing outside, but only if Graphorama
runs without Docker: in a container, it cannot reach the `localhost` of the machine.

The command line has [its own settings](cli.md#tags-suggested-by-ai), on your computer.

## Lost phone, forgotten password

**You have a new phone and still have the old one**: sign in, then *My account* > *Authenticator app*.
Type your password: the page shows a QR code to scan with the new phone.

**The phone is lost**: whoever runs the server creates a rescue code.

```sh
graphorama-server user unlock lou@example.com
```

The command shows 6 digits, only once. Sign in with your usual password, then type these digits
instead of the code of the app. The page shows a QR code: scan it with an authenticator app, type
the code it gives, and you are signed in. The old app no longer works.

**The password is lost too**: add `-new-password`. The command also shows a new password, to change in
*My account* once signed in.

The rescue code works **once**, for one hour, and dies after 5 wrong tries. It never replaces the
password. Give it to the right person by a safe means, such as a phone call.

`user reset <email>` draws a new password and a new secret for the app at once, to type in without
going through the admin, closes every session of the account and revokes the API tokens it created.
`user list` lists the accounts of a portfolio, `user revoke <email>` withdraws
the access to it, with the API tokens the account created there, `user delete <email>` deletes the
account and its tokens. See [Several sites on one server](portfolios.md).

### Sign-in emails

If the server can [send emails](sales.md), each sign-in sends one to the address of the account, with the
date and the IP address. The use of a rescue code sends a different one. If you did not sign in, change your
password in *My account*: this closes the other sessions.

## Settings, appearance and tokens

- **Settings**: language, host names (the first one is the main
  address; the one you are signed in through cannot be removed, and on a server with
  [several sites](portfolios.md) only the instance admin can add one), About and Contact pages in
  Markdown, [watermark](#watermark) of the next published photos, address for order notifications. If the server is
  copied outside it, the date of the last copy and a button to make one now.
- **Appearance**: visual editor with a live preview: ready-made styles, colors, fonts, logo,
  name, home page texts, layouts. The
  changes wait in a draft until you publish them, and a publication can be undone. See
  [themes.md](themes.md).
- **Payment**: the Stripe account that receives the sales of the site. See
  [Sell prints](sales.md#connect-your-stripe-account).
- **Printing**: the Gelato account that prints the orders without intervention. See
  [Sell prints](sales.md#print-automatically-with-gelato).
- **Tokens**: one token per computer that publishes with the `graphorama` command, with an expiry
  date. The token is shown only once; the list shows when it was last used. It belongs to the account
  that creates it and stops working with its access. A token created on the server with
  `token create`, or before this version, belongs to no account: only `token revoke` stops it.

### Watermark

*Settings > Watermark* sets the text, the place, the opacity and the size. 100% is the normal size, from 50%
to 500%; a text too wide for the photo is reduced until it fits.

A watermark in a corner leaves the photo clear, but is easy to crop out. **Repeated over the whole image**
writes it in slanted lines everywhere: a part of it remains whatever the crop. An opacity around 25% keeps it
discreet.

The setting applies to the next photos, sent from the browser or with the `graphorama` command. Update the
command first, because version 1.3.0 and earlier do not know the size and refuse the repeated watermark.

For the **photos already online**, save the setting, then press *Apply the watermark to these photos* at the
bottom of the page. The server makes the three web sizes again, one photo after the other, without taking any
photo offline. Titles, tags, visibility and prints do not change.

It works from a copy of each photo at 2,000 px, without a watermark nor metadata, sent along with the photo and
kept in the private storage: no page and no link gives access to it. Photos sent before version 1.3.1, or with a
logo (`--logo`), have none. Send them again once with [`push --replace`](cli.md). The pictures of
[books](#photo-books) are not concerned: add them again to change their watermark.

### Language

*Settings > Language* sets English or French for the gallery, the administration and the emails of
the portfolio. French applies until a language is chosen. Your own texts (titles, captions, pages)
are not translated. Visitors may keep the previous language for up to a minute, the time a page
stays in the browser cache.

## Security

- Passwords hashed with Argon2id (19 MiB, 2 passes), never stored in clear text.
- Mandatory TOTP code; a code works only once.
- After 5 failures in 15 minutes for an address from the same network, or 20 from the same network
  whatever the address, sign-in is refused there for 15 minutes, even with the right password. A
  network is an IPv4 address or an IPv6 /64. Failures from elsewhere do not block you. 20 wrong
  codes for one account, from all networks together, also close its sign-in for 15 minutes: only
  someone who has the password can cause it, so change it if that happens. Behind a [web server of your own](proxy.md),
  set `BEHIND_PROXY=true` to count per visitor.
- Session of 12 hours at most, closed after 2 hours of inactivity, tied to the portfolio of the
  site address. `HttpOnly`, `Secure`, `SameSite=Lax` cookie (`__Host-` prefix over https).
- Each form carries a token of its own session, and any request coming from another site is
  refused (`Sec-Fetch-Site` and `Origin` headers).
- Changing the password closes the other sessions of the account.

The TOTP secret is encrypted in the database with `SECRETS_KEY`; without this setting, it is stored in clear
text. Protect the database backups as you would passwords.
