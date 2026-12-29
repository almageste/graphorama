# Sell prints online

[Français](fr/sales.md)

Graphorama sells prints, objects and photo books, paid by card with **Stripe Checkout**. The visitor chooses a
format and a quantity on the photo page, orders right away or fills a cart, pays on the Stripe
page, and the order appears in the administration. You then pass it on to the lab.

Sales are optional: without a Stripe account, the photo page shows the formats and their
prices, with a link to the Contact page.

## Before you sell

:::caution
Selling or shipping some products can come with legal obligations. They depend on your country, on your
status and on what you sell. For example:

- **limited editions**: rules may apply to works of art, or to sales made with the status of an artist;
- **books**: a work sold to the public may have to be registered or deposited (legal deposit).

These are only examples, and Graphorama does not check any of it for you. **This is not legal advice**: do
your own research, or ask an expert in the field.
:::

## What the buyer sees

1. On the photo page, they choose a format (Admin > Products, then the page of each photo) and a
   quantity (1 to 10). The button shows the total.
2. With an empty cart, "Order" opens the Stripe payment page, with the watermarked web thumbnail, the format, the
   quantity and the price. Stripe asks for the delivery address.
3. Or "Add to cart": they stay on the page and carry on with their visit. The "Cart" link of the
   menu (with the number of items) leads to the cart page: quantities, removal of an item,
   total, then "Order" opens a single payment page with one line per item. On a phone, a cart
   icon next to the menu shows this number in a red badge.
   If the cart already holds items, "Order" on the page of a photo or a book adds the item to them
   and leads to the cart page: the buyer checks the whole order, then pays once.
4. After the payment, they come back to the "Thank you" page of the gallery, and the cart is
   emptied.

The cart is kept in a browser cookie for 30 days, without an account: it only contains the choices
of the visitor (photo or book, format, quantity), never a price. This cookie is necessary for the service
requested, it is not a tracker. It holds 20 items at most, and 10 copies per item. An item that is
no longer offered (hidden photo or book, withdrawn format) is removed from the cart, with a message.

The price always comes from the catalog, never from the form: changing the page in the browser
does not change the amount. A format below €0.50 (minimum of a card payment) stays displayed,
without online purchase.

## Photo books

A [photo book](admin.md#photo-books) is bought from its page, in the same cart as the prints: one payment
page, one order. The page of the order leads to the book and downloads its PDF, through a private link
valid for 15 minutes. Legal rules may apply: see [Before you sell](#before-you-sell).

- **By hand**: you print the book or take it from your stock, then mark the order as shipped.
- **With [Gelato](#print-automatically-with-gelato)**: on the page of the book, set *Printing* to *Gelato*
  and type the product UID of the book as its lab reference. The order then goes there like a print, with
  the PDF and its number of pages.

Gelato wants a single PDF: the whole cover on one wide page (back, spine, front), a blank page, the inner
pages one by one, then a blank page. A book of 30 inner pages is thus a PDF of 33 pages. Graphorama counts
the pages but does not check their size: open the draft of the first order at Gelato before you print it.

You choose the binding of each book, softcover or hardcover, with its lab reference; visitors do not choose.
Gelato decides where it prints. In December 2026, its softcover books for France were printed in France, and
its hardcover ones in Germany.

Books follow the same rules as prints for the [shipping costs](#shipping-costs).

An ordered book cannot be deleted: hide it, or withdraw it from sale.

## Shipping costs

By default, nothing is added to the price of the products: include the shipping in your prices, or set
the shipping costs in *Admin > Shipping costs*. Graphorama sets no amount of its own.

1. Create a **group**, with the name you want. One group per lab is a good start, since each lab sends its
   own parcel; "Signed prints" can be another, with a higher price if the prints go through your home.
2. Give it a price for the **first copy**, and one for **each extra copy**.
3. On the page of each product, in *Products*, and of each book, in *Books*, choose its group.

In a cart, the products of a group share their shipping, and the costs of the different groups add up.
With €5 then €1 for "Lab", and €15 then €5 for "Signed prints", two prints of the lab and a signed one
cost €6 + €15 = €21 to ship.

- **A rate of its own**: a product, a large size for example, can replace the rate of its group with its
  own. In the parcel of a group, the highest "first copy" price is paid once, and all the other copies pay
  their "extra copy" price. A product with its own rate and no group ships alone.
- **Another price from a given amount**: a group can cost another price, or nothing, once the cart holds
  enough of its products. Only the products of the group count. Example: €3, then €0.01 from €35.
- A product without a group nor a rate ships for free. The *Shipping costs* page lists those for sale.
- The buyer sees the shipping of one copy on the page of the photo or of the book, then the exact amount in
  the cart, on the payment page and in the emails. The names of the groups are only shown to you.
- A size sold in limited editions is a product of its own: put it in the group of the signed prints.
- The rates are the same for all the delivery countries.
- A change applies right away. An order keeps the amount that was paid.

Some products have legal rules on shipping, depending on the country: it is up to you to set prices that
follow them.

## Limited editions

A size sold in limited editions is a product of its own in the catalog, of the type **Numbered art
print**. The other products stay free, without a limit. Legal rules may apply: see
[Before you sell](#before-you-sell).

1. In *Products*, add for example "20 × 30 cm, numbered", of the type *Numbered art print*.
2. On the page of a photo, tick it in *Products on offer* and save. The site does not show it yet.
3. In *Limited editions*, on the same page, fix its number of prints, for example 30. It is now for
   sale.

The number of prints and the register belong to the photo: the same size can have 30 prints on one
photo, 5 on another, and not be offered on a third one. A photo can have several editions, for example
30 in 20 × 30 cm and 2 in 40 × 60 cm. As long as a photo has an edition in a size, its product stays a
numbered art print.

- The public page shows the number of prints, whether they are signed, and how many are left. It is
  kept for a minute by the browsers: the payment checks again.
- An order holds one print of an edition at most, and a cart with a limited print is paid by card
  only. Opening the payment page reserves the print for 41 minutes. The number, the lowest free one,
  is given when the payment is confirmed: it is shown on the "Thank you" page, on the tracking page,
  in the emails and on the page of the order.
- Until the reservation ends, a cookie recognizes the browser that opened the payment page, so that
  a buyer who comes back and starts again is not blocked by their own reservation. It is necessary
  for the purchase and holds nothing but a random number.
- In rare cases, a payment is confirmed long after its page expired, and somebody else bought the
  last print in the meantime. A buyer can also pay twice, from two pages they opened. The order is
  then recorded without a number: the administration and your email tell you to refund this item,
  from your Stripe account.
- **The register**, on the page of the edition, lists every print: number, owner, date, signature and
  state. The sales of the site add themselves. Enter by hand the prints sold elsewhere, given or
  kept, and those made before the edition: their numbers are no longer for sale. Artist's proofs are
  numbered apart (AP 1, AP 2…). The register downloads as CSV.
- Each print has a **certificate of authenticity** to print from the register: photo, author, size,
  number and date of the signature. It does not name the buyer, and states the number of prints
  announced when it was sold, even if you lowered it since. Press *Print the certificate*, then sign it
  by hand.
- Cancelling an order that was not sent to the lab gives its number back. Once at the lab, the print
  may exist: free or withdraw the number yourself in the register. A damaged print can be replaced by
  a new one with the same number. No line is ever erased.
- A purchase in Stripe test mode takes no real number: the register shows it as *Test 1*, *Test 2*…, next
  to the real prints 1, 2…
- With [automatic printing](#print-automatically-with-gelato), Gelato sends a limited print to the
  **author of the photo**, at the address given in *Artists*. They number it, sign it and ship it to
  the buyer, then you mark the order as shipped. If the author has no address, nothing is sent and the
  order page says so. A cart that also holds free prints gives two orders at Gelato: the free prints go
  straight to the buyer. The author is the one of the photo at the time of the sale. The tracking page
  of the buyer never shows the parcel sent to the author.
- The number of prints can change until the first one is numbered. After that it only goes down,
  and prints announced as signed stay so: these are promises to the buyers.
- Once a print is numbered, or being paid for, the product keeps its name and its type in the
  catalog. Its price and its lab can still change: a new lab reference must be for the same size.
- Closing an edition ends its sale for good. An edition can only be deleted while no print is
  numbered.
- Above 30 prints of a photo, the administration shows a reminder about the French tax rules on works of
  art, without blocking anything. It is not legal advice: see [Before you sell](#before-you-sell).

## Connect your Stripe account

Each site is paid on its own Stripe account, connected in its administration.

1. Create an account on [stripe.com](https://stripe.com). **Test mode** works right away, without
   activating the account or giving bank details.
2. In Stripe, open *Developers > API keys* and create a **restricted key**. Allow *write* for
   **Checkout Sessions** and for **Webhook Endpoints**, and nothing else.
3. In the administration, open *Payment*, paste the key and type your password.

That is all: Graphorama checks the key and creates the webhook, the address that Stripe calls once
a payment is collected. The Order button appears on the photos that have a format for sale. Start
with a test key (`rk_test_…`) and pay with the card `4242 4242 4242 4242`; then enter a live key
(`rk_live_…`) to sell for real. A live key is only accepted if the site is on https.

The key is encrypted with `SECRETS_KEY`, a setting of the server that the
[installation with one command](install.md) already contains, and it is never shown again: the
page only gives its last four characters. Without `SECRETS_KEY`, no account can be connected.

- **Renew the key**: enter the new one in the same page. If it belongs to the same Stripe account,
  the webhook does not change.
- **Change the account, or disconnect it**: the previous key is erased. A payment already open
  still gives its order, for a week. After that, you can delete the webhook named "Graphorama" in
  *Developers > Webhooks* of the previous account.

Delivery is limited to France by default: `STRIPE_SHIPPING_COUNTRIES=FR,BE,CH` changes it, for all
the sites of the server.

### On the server instead

The person who runs the server can also set an account with environment variables. It only serves
the **first site** of the server, as long as this site has no account of its own.

```
STRIPE_SECRET_KEY=rk_test_…
STRIPE_WEBHOOK_SECRET=whsec_…
```

Create the webhook by hand in *Developers > Webhooks*, with the URL
`https://<your site>/webhooks/stripe` and the events `checkout.session.completed` and
`checkout.session.async_payment_succeeded`: Stripe then shows its secret `whsec_…`. For a server on
your computer, `stripe listen --forward-to localhost:3000/webhooks/stripe` (Stripe CLI) gives a
temporary one.

The server refuses to start if this configuration is incomplete, and refuses a live key if the site
is not on https. On startup, the log shows `payment="stripe (test mode)"`.

### The price paid

The buyer always pays the price shown on the gallery, in euros: each payment session turns off the
automatic currency conversion of Stripe (Adaptive Pricing), even if it is enabled in the
dashboard.

## The order

When the payment is collected, Stripe calls the webhook. Graphorama:

- checks the signature (HMAC-SHA256 with the secret of the webhook) and refuses a notification older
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

## The page of the buyer

Each order has a page of its own, whose link is in the confirmation email and on the "Thank you" page.
It shows the progress (paid, at the lab, shipped, delivered), the items, and the tracking number when the
order is printed [with Gelato](#print-automatically-with-gelato). For an order printed by hand, it follows
the status you choose in the administration.

Whoever has the link can read the page. It therefore shows no name, no address, no amount and no file, and search
engines do not index it. The link cannot be guessed. The page of an order in the administration also
links to it, so that you can send it again.

## Print automatically with Gelato

[Gelato](https://www.gelato.com) prints and ships an order for you, close to the buyer. It is optional:
without it, you send each order to your lab yourself.

1. In your Gelato account, add a payment method, then create an API key in the *Developer* section.
2. In the administration, open *Printing*, paste the key and type your password. Like the Stripe key, it is
   encrypted with `SECRETS_KEY` and never shown again.
3. In *Products*, set the printing of a product to *Gelato* and type its lab reference: the product UID
   of the Gelato catalog. Graphorama checks that Gelato knows it.

You choose what happens when an order is paid:

- **draft** (at first): the order waits at Gelato. Nothing is printed nor billed until you click
  "Print the order" on its page in the administration;
- **print as soon as an order is paid**: nothing left to do. The email to the photographer is then only
  sent if a notification address is set.

An order paid in the test mode of Stripe always stays a draft, whatever this setting: a test card costs nothing to
the visitor, whereas Gelato would bill you for a real print.

Gelato bills you for each print; the buyer pays you the price of your catalog. Mind the difference: it
is not checked.

Gelato receives the name, the address and the email of the buyer, and a private link to the print file,
valid for 15 minutes. The buyer never receives this file.

If an order cannot be sent, you receive an email and its page says why: no print file, unknown lab
reference, refused key, or an address that is too long for the labels of Gelato (25 characters for the
first name and for the last name, 35 for each line, 30 for the city). Nothing is cut: correct it there and
click "Try again". An order whose reply was lost is looked for at Gelato before it is sent again, so that it is
never printed twice.

An order cancelled in the administration is cancelled at Gelato too, as long as it is not printed. When
some items are not printed by Gelato, the order stays in those to process: print the draft first, then send the
others to your lab and mark the order as sent.

If you connect another Gelato account, the orders already sent stay in the previous one: follow and cancel
them there. Graphorama tells you when an order cancelled here may still be printed.

### Follow the orders

For the states and the tracking number to come back by themselves, tell Gelato where to report them. In the
*Developer* section of your Gelato account, create a webhook with what the *Printing* page gives you:

- its address, `https://<your site>/webhooks/gelato/<identifier>`, with the HTTP POST method;
- the events *order status updated* and *order item tracking code updated*;
- the authorization type HMAC-SHA256, with the header `X-Gelato-Signature` and the secret shown after your
  password.

The order then moves to "sent to the lab" and "shipped" on its own, and its page shows the parcel. You
receive an email when Gelato needs you: order on hold, failed, cancelled or returned. Without a
webhook, the "Read the state at Gelato" button on the page of an order does the same on request.

If you disconnect Gelato and connect it again, the secret changes: copy the new one into the webhook.

An order that failed or was cancelled at Gelato is not sent again by Graphorama: have it printed again
there or by hand. A refund is made in Stripe.

The print file must fit the proportions of the product: Graphorama does not check it.

## Emails

Once the order is recorded, two emails are sent, in the language of the portfolio:

- to the photographer: photo, format, quantity, amount paid, buyer and delivery address, with a
  link to the order in the admin. "Reply" writes to the buyer. It goes to the notification address
  of the settings, otherwise to the accounts of the portfolio;
- to the buyer: the summary of their order, with the link to follow it. "Reply" writes to the photographer if a notification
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
`MAIL_FROM` (see `.env.example`). Any SMTP server will do: that of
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
paid session again, like the "Resend" button of the Stripe dashboard. Its payments are test payments; the
`-live` option presents them as real ones, to try printing without confirmation.

Its test keys `sk_test_alpha` and `sk_test_beta` belong to two other accounts: connect them in the
*Payment* page of two sites (with `SECRETS_KEY` set) to try separate accounts. The payment page names
the account that is paid.

To try automatic printing, start the fake Gelato (`go run ./tools/fake-gelato`), set
`GELATO_API_URL=http://localhost:12112` on the server and connect the key `fake-gelato-key` in *Printing*. The
orders show up on http://localhost:12112, where you can also copy the webhook and move them forward.

To see the emails locally, start Mailpit (`docker run -p 1025:1025 -p 8025:8025 axllent/mailpit`)
and add `SMTP_HOST=localhost SMTP_PORT=1025 SMTP_TLS=none MAIL_FROM=gallery@example.com`: the
emails show up on http://localhost:8025.

`STRIPE_API_URL` is only for trials: the server refuses it with a live key.
