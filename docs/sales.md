# Sell prints online

[Français](fr/sales.md)

Graphorama sells prints (or objects), paid by card with **Stripe Checkout**. The visitor chooses a
format and a quantity on the photo page, orders right away or fills a cart, pays on the Stripe
page, and the order appears in the administration. You then pass it on to the lab.

Sales are optional: without a Stripe configuration, the photo page shows the formats and their
prices, with a link to the Contact page.

## What the buyer sees

1. On the photo page, they choose a format (Admin > Products, then the page of each photo) and a
   quantity (1 to 10). The button shows the total.
2. "Order" opens the Stripe payment page, with the watermarked web thumbnail, the format, the
   quantity and the price. Stripe asks for the delivery address.
3. Or "Add to cart": they stay on the page and carry on with their visit. The "Cart" link of the
   menu (with the number of prints) leads to the cart page: quantities, removal of an item,
   total, then "Order" opens a single payment page with one line per print.
4. After the payment, they come back to the "Thank you" page of the gallery, and the cart is
   emptied.

The cart is kept in a browser cookie for 30 days, without an account: it only contains the choices
of the visitor (photo, format, quantity), never a price. This cookie is necessary for the service
requested, it is not a tracker. It holds 20 items at most, and 10 copies per item. An item that is
no longer offered (hidden photo, withdrawn format) is removed from the cart, with a message.

The price always comes from the catalog, never from the form: changing the page in the browser
does not change the amount. A format below €0.50 (minimum of a card payment) stays displayed,
without online purchase.

## Configure Stripe

1. Create an account on [stripe.com](https://stripe.com). **Test mode** works right away, without
   activating the account or giving bank details.
2. In *Developers > API keys*, copy the secret test key (`sk_test_…`). To limit its rights, create
   a restricted key instead (`rk_test_…`) with only the "Checkout Sessions: write" permission.
3. Set the environment variables of the server:

   ```
   STRIPE_SECRET_KEY=sk_test_…
   STRIPE_WEBHOOK_SECRET=whsec_…    # next step
   STRIPE_SHIPPING_COUNTRIES=FR     # delivery countries, separated by commas
   ```

4. In *Developers > Webhooks*, add a destination:
   - URL: `https://<your site>/webhooks/stripe`;
   - events: `checkout.session.completed` and `checkout.session.async_payment_succeeded`.

   Stripe then shows the signing secret `whsec_…`: this is `STRIPE_WEBHOOK_SECRET`. For a server
   on your computer, `stripe listen --forward-to localhost:3000/webhooks/stripe` (Stripe CLI)
   gives a temporary secret.

The server refuses to start if the configuration is incomplete, and refuses a live key
(`sk_live_…`) if the site is not on https. On startup, the log shows `payment="stripe (test mode)"`.

The buyer always pays the price shown on the gallery, in euros: each payment session turns off the
automatic currency conversion of Stripe (Adaptive Pricing), even if it is enabled in the
dashboard. Delivery is limited to France by default.

## The order

When the payment is collected, Stripe calls the webhook. Graphorama:

- checks the signature (HMAC-SHA256 with `STRIPE_WEBHOOK_SECRET`) and refuses a notification older
  than 5 minutes, which prevents an old notification from being replayed;
- creates the order with the "paid" status, with the amount actually paid, the delivery address
  and the email address of the buyer; it appears in *Admin > Orders*;
- creates only one order per payment: Stripe may send the same notification again, the answer is
  the same and nothing is duplicated.

An order contains one or more items: photo, format, quantity and unit price, with the title and
the label of the format at the time of purchase. The items travel in the metadata of the Stripe
session (`graphorama_item_0`, `graphorama_item_1`…), set by the server and returned signed.

The "Thank you" page repeats the items, the total and the order number, without the name or the
address of the buyer. If the notification has not arrived yet, it announces a payment being
confirmed.

If a photo was hidden in the meantime, the order is recorded anyway. A payment page expires after
31 minutes; during that time (and 10 more minutes, to let the notification arrive), its photos and
products cannot be deleted: the admin offers to hide them or withdraw them from sale, then to
delete them later. A payment that was collected therefore always finds its photo and its print
file.

**Known limit: delayed payment methods.** With a SEPA direct debit or a bank transfer, enabled in
the Stripe dashboard, the money arrives several days after the payment page
(`checkout.session.async_payment_succeeded`). The protection, however, stops 41 minutes after the
payment was opened. If a photo or a product of this payment is deleted in the meantime, the
payment is collected but the order cannot be recorded: the webhook fails, and Stripe reports it in
its dashboard. As long as these methods are enabled, hide a photo rather than deleting it, or wait
a few days. The methods offered today (card and instant payments) are not affected.

A notification that is properly signed but has unexpected content receives an "unexpected content"
error, distinct from a refused signature, and appears as an error in the log.

Each connection (IP address, or /64 block in IPv6) can open 20 payments per 10-minute window:
beyond that, the photo page (or the cart) asks to try again later. This prevents a script from
filling the Stripe dashboard or exhausting its call limit.

## Emails

Once the order is recorded, two emails are sent, in the language of the portfolio:

- to the photographer: photo, format, quantity, amount paid, buyer and delivery address, with a
  link to the order in the admin. "Reply" writes to the buyer. It goes to the notification address
  of the settings, otherwise to the accounts of the portfolio;
- to the buyer: the summary of their order. "Reply" writes to the photographer if a notification
  address is set in the settings; otherwise the email does not invite a reply (the address of an
  account is used to sign in to the admin and is never shown).

The name and address entered by the buyer at Stripe are limited to 200 characters each and
presented as such in the photographer's email. A buyer's email address in Unicode (`élodie@…`) is
refused when sending: the order page reports it, and you then have to write to the buyer from your
own mailbox. The log only shows masked addresses (`c***@example.com`).

Stripe only sends a receipt to the buyer if the *Settings > Customer emails > Successful payments*
option is enabled (never in test mode). Graphorama does not promise it.

The email never contains a link to the print file: a signed link only lives for 15 minutes. The
link leads to the order page; after sign-in, the admin comes straight back to it, and the
"Download the print file" button then creates a fresh signed link. The file is downloaded, never
opened in the browser.

The texts are in the theme, one file per language (`templates/mail/order-admin.en.txt`,
`order-customer.en.txt`…).

Configuration: `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, `SMTP_USERNAME`, `SMTP_PASSWORD` and
`MAIL_FROM` (see `.env.example`). Any SMTP server will do: Scaleway Transactional Email, that of
your hosting provider, or a test inbox such as Mailtrap or Mailpit for trials (emails are held
there, nobody receives them).

An email that could not be sent does not prevent the order from being recorded. The order page
shows the state of each email and offers "Send the missing emails"; a new notification from Stripe
also catches up on missing emails, without ever sending them twice: each email is first claimed in
the database, and a simultaneous notification or click finds it claimed. A claim older than
5 minutes (server stopped while sending) can be taken over. Emails leave right after the answer to
Stripe, which expects a quick one. Without `SMTP_HOST`, emails are only reported in the log.

## Try it without a Stripe account

A fake Stripe is provided for trials and demos. It mimics the API, shows a dummy payment page and
sends the signed notification to the gallery:

```
go run ./tools/fake-stripe -webhook http://localhost:3000/webhooks/stripe
STRIPE_SECRET_KEY=sk_test_fake STRIPE_WEBHOOK_SECRET=whsec_fake \
  STRIPE_API_URL=http://localhost:12111 go run ./cmd/server
```

The fake Stripe also accepts `POST /c/pay/<session>/resend`, which sends the notification of a
paid session again, like the "Resend" button of the Stripe dashboard.

To see the emails locally, start Mailpit (`docker run -p 1025:1025 -p 8025:8025 axllent/mailpit`)
and add `SMTP_HOST=localhost SMTP_PORT=1025 SMTP_TLS=none MAIL_FROM=gallery@example.com`: the
emails show up on http://localhost:8025.

`STRIPE_API_URL` is only for trials: the server refuses it with a live key.
