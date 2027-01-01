# Product specification: Graphorama, a free multi-portfolio photo gallery

> Entry point of the repository for Claude Code. Version 1.30, 1 January 2027 (F-34: size of the watermark, repeated watermark; F-93: web files made again by the server). Version 1.29, 31 December 2026 (F-91: band of the demonstration site). Version 1.28, 30 December 2026 (J13: master folders and `graphorama sync`, F-86 to F-90, F-24). Version 1.27, 30 December 2026 (J11: prints with a margin, F-81 to F-85, Q-12). Version 1.26, 29 December 2026 (F-40: "Order" takes the cart into account, cart icon on phones). Version 1.25, 29 December 2026 (F-80: shipping costs of the books). Version 1.24, 29 December 2026 (F-79: the book of a series). Version 1.23, 29 December 2026 (F-77: binding chosen in the admin, no restriction on the country; Q-11 settled: Gelato). Version 1.22, 29 December 2026 (J7: books are back, printed in France, F-44, F-77, Q-11; J12: composing a book, F-78). Version 1.21, 29 December 2026 (F-80: shipping costs). Version 1.20, 28 December 2026 (F-70: numbered art prints are a product type). Version 1.19, 28 December 2026 (J10: limited editions and artists, F-70 to F-76). Version 1.18, 28 December 2026 (F-56: installer in French and in English). Version 1.17, 27 December 2026 (the target is an ordinary server: principles, F-57, S-07, architecture, cost; books skipped for now, F-44; milestone JO, public opening). Version 1.16, 26 December 2026 (F-69: copy of the server outside it, on request). Version 1.15, 25 December 2026 (F-43: a test payment never prints; S-07: print keys). Version 1.14, 25 December 2026 (J6: F-43, F-47, S-06, S-07). Version 1.13, 25 December 2026 (security review after J8: F-34, F-52, F-56, S-01, S-02, S-03, S-07). Version 1.12, 25 December 2026 (Q-03: the image, the installation and the documentation are only checked when their files change). Version 1.11, 25 December 2026 (F-67: icon of the site). Version 1.10, 25 December 2026 (S-03: rescue code and QR code in the admin). Version 1.9, 24 December 2026 (decisions on the result of J8: F-34, F-39, F-52, F-65; AI tags for uploads from the admin, F-27; F-47: one Stripe account per portfolio, before J6 and J7). Version 1.8, 24 December 2026 (F-58: documentation site on graphorama.app, in J8). Version 1.7, 24 December 2026 (specification translated into English, with the English addresses of the gallery; no change in scope). Version 1.6, 24 December 2026 (order of the milestones: J5, translation, J8, J6, J7; J8 refocused on self-hosting a showcase, F-55 to F-57 and F-65 to F-68; J7 directly through the Lulu Print API, F-44; HelloAsso postponed until after J8). Version 1.5, 21 December 2026 (F-41: the order email leads to the order page, never a signed link; F-46: order tracking for the buyer, and code translated into English; F-54: gallery in a subfolder, in J5; Q-03 settled: cart, F-40 with several items). Version 1.4, 17 December 2026 (a photo in several series, F-10). Version 1.3, 12 December 2026 (Graphorama name; move to Go, a single module; batch upload from the admin). Version 1.2: hexagonal architecture, optional integrations, themes.
> Status: the choices still open are listed in section 13: do not settle them without the maintainer.

## 1. Vision

A **free** web application (AGPL-3.0) that lets a photographer, then an association, publish one or more **dynamic** photo portfolios and sell **prints, objects and books** made on demand. Everything is hosted in France at very low cost.

The first user is an amateur photographer. The goal of phase 1 is to **test the interest of the public** with about 100 pictures. In the long run (a bonus, but one that shapes the design from now on), the same software must let associations put their portfolio online simply.

### Non-negotiable principles

1. **Free and reusable**: AGPL-3.0 license, no proprietary dependency that cannot be replaced, installation documentation for a non-specialist.
2. **Multi-portfolio from the data model up**: every piece of data belongs to a portfolio (tenant). One instance can serve several.
3. **No redeployment to publish**: adding, changing or removing a photo requires neither a build nor a deployment.
4. **The originals are never online**: the public only receives compressed, watermarked JPEGs, without sensitive metadata.
5. **Portable**: the target is an ordinary server (VPS, community hosting provider), with a standard setup: a container or a Go binary, PostgreSQL, a web server in front. Nothing depends on one hosting provider.
6. **Light**: runs on the smallest server of a hosting provider, small pages, little JavaScript on the client side.
7. **Hexagonal architecture**: the domain depends on nothing external. It exposes ports, implemented by adapters (see §6).
8. **Every integration is optional**: payment, printing, AI, email, S3 storage and hosting provider can be absent or replaced. The application starts and stays useful with the bare minimum, a database and a local disk.
9. **Customizable**: CSS and layout can be changed for each portfolio, without touching the code (themes).

## 2. Users

| Role | Main need |
|---|---|
| Visitor | Browse the photos, filter by tag or series, see the technical data, order a print. |
| Buyer | Pay simply, receive a confirmation, get the delivery. |
| Photographer (portfolio admin) | Publish quickly from their computer, manage tags, series, prices and orders. |
| Instance admin | Install the instance, create the portfolio(s), manage domains and accounts. In phase 1, this is the photographer. |

## 3. Scope

### Phase 1: public gallery and orders handled by hand (MVP)

- One portfolio, about 100 photos with tags, series and EXIF.
- Dynamic public gallery: home page, series, tag filters, photo page.
- Command-line upload script (CLI) from the photographer's computer.
- **Tags suggested by AI** during the upload, to be approved by the photographer (no AI tag is published without approval).
- Minimal web admin: tags, series, featured photos, prices, visibility, review of the suggestions.
- Print purchases through Stripe Checkout. The order is **sent by email** to the photographer, who places it with the lab by hand.

### Phase 2: translation, then self-hosting (milestones JT and J8)

The order of the phases changed on 24 December 2026: self-hosting comes before automatic printing.

**Translation (JT)**, to be finished **before making the repository public**:

- All the code and the CLI in English: comments, log and error messages, help and output of the CLI. Identifiers are already in English.
- Interface of the gallery and the admin in French and in English, with a language set per portfolio (F-55).
- Public documentation in English **and** in French.
- `SPEC.md` and `CLAUDE.md` translated into English, and commit messages in English from JT on (settled on 24 December 2026).

**Self-hosting (J8)**: a person who is not a developer installs **their own instance** and publishes a **showcase on it, without sales**. The pilot is a sole trader who only wants to show their work and customize their site easily.

- Installation on a VPS with a single command (F-56), and a guide in French and in English (F-57).
- Uploading photos from the admin, without a command line (F-39).
- Documentation site on `graphorama.app`, static, in French and in English (F-58).
- Visual appearance editor with live preview, ready-made styles, logo and home page texts (F-65 to F-68).
- Sharing one instance between several portfolios (one domain and its accounts per portfolio, F-52) comes **after** self-hosting, at the end of J8 (Q-09).
- Not in J8: sales through HelloAsso (postponed until after J8, Q-06) and free movement of the blocks of a page.

### Phase 3: automatic printing (milestone J6), then public opening (JO)

- Automatic creation of orders at Gelato, shipping tracking, tracking page for the buyer (F-46) (J6).
- Public opening of the repository and first version (JO). Sales stay in test mode on the first site until the legal framework is settled (Q-07).

### After version 1.0: limited editions (milestone J10)

- An artist fixes the number of prints of a photo in one size, and Graphorama keeps the register of the numbered prints (F-70 to F-75).
- Several artists can share a site: each photo has its author (F-76).

### After version 1.0: photo books (milestones J7 and J12)

- Selling photo books whose PDF is ready, printed on demand (F-44, F-77), and offered on the page of their series (F-79) (J7).
- Later: composing the book from a series, with texts, in the admin (F-78) (J12).

### After version 1.0: prints with a margin (milestone J11)

- A print can be smaller than its sheet, centered on it, with an unprinted margin around it; the photographer and the buyer see the framing before the order (F-81 to F-85). To be built after the test print.

### Out of scope (for now)

- Selling or downloading digital files.
- Private galleries for clients.
- Customer accounts (the cart is kept in the browser, without an account).
- VAT, invoices and legal obligations: postponed, phase 1 tests the interest.
- Visit statistics with trackers.

## 4. Functional requirements

The identifiers (F-xx) serve as references in tickets and commits.

### Public gallery

- **F-01** Home page: featured photos, list of the series.
- **F-02** Series page: responsive grid of the photos of the series, in a manual order.
- **F-03** Filter by tag (combinable: tag A **and** tag B) and by series, with shareable URLs (`/tags/mountain`, `?tag=a&tag=b`).
- **F-04** Photo page: large image, title, caption, date, series, tags, technical data (camera, lens, focal length, aperture, shutter speed, ISO), formats for sale with their price, "Order a print" button.
- **F-05** Keyboard navigation between the photos of a series (previous, next), without mandatory JavaScript.
- **F-06** Responsive images (`srcset`, three sizes), lazy loading, declared dimensions to avoid layout shifts.
- **F-07** Sharing metadata (Open Graph) with a watermarked thumbnail.
- **F-08** Editable "About" and "Contact" pages (Markdown) for each portfolio.
- **F-09** RSS or Atom feed of the latest photos, and a sitemap.
- **F-10** *(requested on 17 December 2026, milestone J2)* The same photo can belong to several series, with its own rank in each. The page shows all its series; the arrows and "In the same series" follow the series the visitor comes from (`?series=`), otherwise the first one in the order of the series.

### Themes and customization

- **F-60** The whole presentation goes through a **theme**: design tokens as CSS variables (colors, fonts, spacing, radii), style sheet, and layout templates. The core contains no hard-coded style.
- **F-61** A plain and accessible default theme, shipped with at least two gallery layouts: regular grid and masonry, plus a full-screen variant for the photo page.
- **F-62** For each portfolio: choice of the theme and the layout, token overrides (colors, fonts), and optional **custom CSS**, injected after the theme.
- **F-63** The templates (`html/template`) of a theme can be overridden one by one: a theme only declares the templates it replaces, the others come from the default theme. Themes are `themes/<name>` folders, embedded in the binary or loaded from the disk on startup.
- **F-64** Templates only receive **view models** (data ready to display), never access to the database or the adapters. A theme therefore cannot break the business logic.
- **F-65** *(J8, specified on 24 December 2026)* **Visual editor** in the admin: colors, fonts and predefined layout, with a live preview on computer and on phone. Nothing changes on the public site before the changes are published. Custom CSS (F-62, S-10) stays available in an "Advanced" part. No free movement of blocks. The settings of the appearance (colors, fonts, layout, texts, custom CSS) can be exported to a file and imported from one, so that an association can share its own; page templates are not part of it, they stay in a theme folder (F-63) (settled on 24 December 2026).
- **F-66** *(J8)* **Ready-made styles**: a few sets of colors, fonts and layout, to choose in one click and then adjust in the editor.
- **F-67** *(J8)* **Logo, icon and home page texts** that can be changed from the editor, without touching the code. The icon (browser tab, home screen of a phone) is set for each portfolio, on any installation, without a deployment (requested on 25 December 2026).
- **F-68** *(J8)* **Contrast alert**: the editor warns when the chosen colors make the text hard to read (contrast below level AA, see quality requirement Q-04).

### Publication (`graphorama push` CLI)

- **F-20** Input: one or more files exported from darktable (full-definition JPEG or TIFF), plus an optional description file (YAML: title, caption, tags, series, formats for sale).
- **F-21** Reads the EXIF (in pure Go) and extracts the technical fields listed in F-04. **GPS coordinates never published** by default.
- **F-22** Local production, without any computation on the server at upload:
  - three web sizes (for example 480, 1200 and 2000 px wide), JPEG quality ~80, sRGB profile, embedded **watermark**, **all metadata removed**;
  - a full-definition print file without a watermark, **only if the photo is for sale**;
  - a private copy at the largest web size, without a watermark nor metadata (F-93).
- **F-23** Upload: web sizes to the public bucket, print file to the private bucket, creation or update of the photo through the admin API. The photo is visible as soon as the upload ends.
- **F-24** Idempotence: running `push` again on the same photo updates it without a duplicate (identity = digest of the source file or identifier in the YAML). A photo already online under another identity is recognized too (F-88).
- **F-25** `--archive` option: sends the original (RAW + XMP) to the cold archive (S3 bucket of class Glacier, or folder). The archive is independent of the gallery and never read by the application.
- **F-26** Commands `graphorama list`, `graphorama hide <id>` and `graphorama delete <id>` (deletion also removes the files from the buckets).
- **F-27** Tag suggestions by AI: during the upload, the CLI submits to a vision model a 1200 px copy generated in memory, without metadata or watermark (the watermark would skew the tags). The model also receives the list of existing tags of the portfolio and the useful EXIF (focal length, date), and must **favor existing tags** before suggesting new ones. It returns 3 to 10 tags with a confidence score, plus optionally a title and an alternative text. JSON output validated by a schema. *(J8)* An upload from the admin (F-39) offers the same suggestions, asked by the server, if an AI provider is configured on it; they are always saved as pending.
- **F-28** Review in the terminal: `graphorama push --review` shows the suggestions and lets the user accept them, remove them or add some before publication. Without `--review`, the suggestions are saved as **pending** and the photo is published with only the tags of the YAML.
- **F-29** Suggestions are optional: `--no-ai` turns them off, and an outage or a timeout of the provider never prevents the publication. `graphorama suggest <id|--all>` runs the suggestions again on photos already online.

### Web admin

- **F-30** Secure sign-in (see S-03).
- **F-31** Editing a photo: title, caption, tags, series, order, featured, visibility (published, hidden).
- **F-32** Management of series and tags (rename, merge).
- **F-33** Product catalog for each portfolio: format, medium, sale price, product reference of the lab. Types: print, numbered art print (F-70), object, book. Each photo chooses the products it offers.
- **F-34** Portfolio settings: domain, watermark (text or PNG, position, opacity; size from 50% to 500% of the normal one, and a position that repeats it over the whole image so that no crop removes it, requested on 1 January 2027), notification email address. The name and the home page texts are changed in the appearance editor (F-67) (settled on 24 December 2026). On an instance with several portfolios, only the instance admin adds a domain (F-52).
- **F-93** *(requested on 1 January 2027)* **Watermark of the photos already online**: a button of the settings makes the web files of every photo again with the current watermark. The server starts from the private copy of F-22, sent by the CLI and by the browser with every photo, for sale or not (settled on 1 January 2027); it is the only image processing on the server, one photo at a time, in the background. Titles, tags, visibility and prints do not change, and a photo stays online meanwhile. A photo sent without this copy (version 1.3 and earlier, `--logo`) is counted and must be sent again once.
- **F-35** List of the orders with their status: paid, sent to the lab, shipped, cancelled.
- **F-36** Review queue of the suggested tags: for each photo, the pending suggestions appear next to the approved tags. They are accepted or rejected one by one, or all those above a confidence threshold. A new suggested tag can be renamed or merged with an existing tag when accepting it.
- **F-37** A rejected suggestion is no longer offered for this photo. The acceptance rate per provider is displayed, to judge how useful the AI is.
- **F-38** Appearance settings (F-62): theme, layout, colors, fonts and custom CSS, as simple fields.
- **F-39** *(J8, requested on 12 December 2026)* Batch upload from the web admin, with no tool to install, for people who do not use the command line. The processing (three sizes, watermark, removal of metadata, print file) happens **in the browser** before the direct upload to the storage by presigned URL: the server processes no image (except F-93) and stays light. Possible fallback: background processing on the server, behind the same `ImageProcessor` port. Same tests as F-22 (no EXIF or GPS, watermark, dimensions). The JavaScript needed stays limited to the admin (P-01). Settled on 24 December 2026: all the processing starts when *Publish* is pressed, and the accepted formats are those the browser can read (JPEG everywhere; HEIC in Safari). Tags suggested by AI are an option of the server: without a key, nothing is offered nor sent.

### Sales

- **F-40** Cart: the visitor adds several prints (photo, format, quantity) to a cart kept in their browser, without an account, then "Order" opens a **Stripe Checkout** session with one item per line (delivery address collected by Stripe). Buying directly from the page of a photo or a book remains possible while the cart is empty; otherwise "Order" adds the item to the cart and leads to the cart page, so that nothing already chosen is left out. On a phone, a cart icon with the number of items stays in sight next to the menu. The order keeps each item, with the title and the label of the product at the time of purchase.
- **F-41** The Stripe webhook (verified signature) records the order and sends the admin an email with the photo, the product, the address and a link to the order page in the admin. That page creates, on click, the short-lived signed link to the print file (S-01). The email never contains a signed link. With automatic printing (F-43) it is no longer needed: it is only sent if an order tracking address is set (optional), or if the order holds a limited print to sign and ship (F-74). The buyer never receives a link to the admin or to a file.
- **F-42** Confirmation email to the buyer (the Stripe receipt may be enough in phase 1).
- **F-43** *(J6)* Automatic creation of the order at **Gelato** (printing in France) with a signed link to the print file. Statuses updated by the Gelato webhook. Each portfolio connects its own Gelato account in the "Printing" page of its admin (key encrypted, S-07). Orders start as drafts that the photographer confirms; printing without confirmation is a setting, which a payment in test mode ignores: it always stays a draft. A failure is reported by email and on the page of the order, where the address can be corrected and the order sent again; an order is never sent twice. The notifications move the order to "sent to the lab" and "shipped" and bring the tracking number; the photographer gets an email when Gelato needs them (on hold, failed, cancelled, returned). A button reads the state on request.
- **F-44** *(J7, requested again on 28 December 2026)* **Photo books.** The photographer brings a book already laid out, as a PDF. Each book has its own page: title, text, cover, a few pages as pictures, and a product of type "book" with its price and its lab. A book is bought like a print, in the same cart. The PDF is private, like a print file (S-01), and its pages are counted when it is uploaded. A book sold by hand (copies already printed) needs no PDF. With automatic printing, the order goes to the lab under the same rules as F-43: draft by default, a test payment never prints, an order is never sent twice.
- **F-77** *(J7, requested on 28 December 2026)* **Binding of the books.** Softcover or hardcover is chosen by the photographer in the admin, for each book, through the product of the lab; the buyer does not choose. The lab decides where it prints: there is no restriction on the country.
- **F-78** *(J12, requested on 28 December 2026, not to be built yet)* **Composing a book** from a series in the admin, with texts: title, introduction, captions, pages of text. Graphorama produces the PDF, which is then sold as in F-44.
- **F-79** *(J7, requested on 28 December 2026)* **The book of a series.** In the admin, a book can be linked to one series. The page of the series then offers it, with its cover, its format and its price, and the page of the book leads back to the series. A hidden book is not offered; a book that is not for sale is shown without a price. A series can have several books, such as a softcover and a hardcover. Deleting the series keeps its books; merging it moves them.
- **F-45** Payment and printing providers go through interfaces (`PaymentProvider`, `PrintProvider`), so that HelloAsso, Prodigi or a local lab can be added without touching the core.
- **F-46** *(J6, requested on 21 December 2026)* Order tracking for the buyer: the confirmation email (F-42) contains a unique link to a signed page that shows the state of the order (paid, at the lab, shipped, tracking number). This page never gives access to a file: files are never sent to the buyer. The link is an unguessable identifier of the order, without personal data in the URL. The page shows no name, address or amount either, and search engines do not index it.
- **F-47** *(prerequisite of J6, requested on 24 December 2026)* One Stripe account per portfolio: on a shared instance, the sales of each portfolio go to its own account, connected in the "Payment" page of its admin with a restricted key; Graphorama then creates the webhook. The key is encrypted (S-07), never shown again, and the password is asked at each change. A replaced or withdrawn account loses its key, and the payments already open still give their order. The account of the environment variables only serves the first portfolio, as long as it has none of its own.
- **F-80** *(requested on 29 December 2026)* **Shipping costs**, set by the photographer in the admin. They create the **shipping groups** they want (one per lab, signed prints that go through their home…), each with a price for the first copy, a price for each extra copy, and optionally another price, or none, from a given amount of products of the group. A product, or a book (F-44), belongs to one group at most, and can have a rate of its own. In a cart, the costs of the groups add up. The buyer sees them before paying; the order keeps the amount paid. Without a group nor a rate, shipping is not charged. The software imposes no legal minimum: the photographer sets their prices. The rates are the same for all the delivery countries.

### Limited editions *(J10, requested on 28 December 2026)*

- **F-70** **Edition**: a size sold in limited editions is a product type of its own, the **numbered art print** (F-33): a photo that offers it only shows and sells it once it has an edition in this size. For a photo in one of these sizes, the artist fixes the number of prints (30 in 20 × 30 cm, for example). Each edition has its own numbers: another size of the same photo has an edition of its own (2 in 40 × 60 cm), and the ordinary prints stay free. The number can change until the first print is numbered; after that it can only go down, or the edition can be closed. It is a promise to the buyers.
- **F-71** The page of the photo tells which sizes are limited, how many prints the edition has, whether they are signed, and how many are left. A sold-out size stays displayed, without a purchase button; the other sizes stay for sale.
- **F-72** **Never the same number twice.** Opening a payment page reserves a print until the page expires; the number, the lowest free one, is given when the payment is confirmed. An order holds one print of an edition at most, and a cart with a limited print is paid by card only: a delayed payment could be confirmed after the reservation. If a very late confirmation finds the edition sold out, the order is recorded without a number and the photographer is told to refund it. A payment in test mode takes no real number.
- **F-73** **Register** of each edition: number, date, order or holder, signature, state. Prints sold elsewhere, given or kept are entered by hand. Artist's proofs are numbered apart (AP 1, AP 2…) and never sold online. A cancelled print gives its number back; a destroyed one does not, but a replacement can carry its number. No line is ever erased. Export in CSV.
- **F-74** With automatic printing (F-43), a limited print is sent to the **author of the photo**, who signs it and ships it to the buyer. A cart can therefore give several orders at the lab, one per recipient. The buyer never sees the shipment to the author as their own. The number appears in the emails and on the tracking page (F-46).
- **F-75** **Certificate of authenticity** to print for each copy: photo, author, size, number, date.
- **F-76** **Artists**: each portfolio has a list of artists (name, and a delivery address that is never public), and each photo has an author, by default the one of the portfolio. A series can mix the photos of several artists. Payments still go to the only account of the portfolio (F-47): sharing them between the artists is done outside Graphorama.

The software sets no maximum of its own, since the rules depend on the country. The admin reminds the photographer of the French limit for works of art (30 prints of a photo, all sizes and media together) when an edition goes past it, without blocking anything.

### Prints with a margin *(J11, requested on 29 December 2026, to be built after the test print)*

- **F-81** **Sheet and image**: a product of type print or numbered art print (F-33) can state the size of its sheet and the size of its image, in centimeters. The image is **always centered** on the sheet, so the margins follow: left and right are equal, top and bottom are equal. Typing a single margin fills the size of the image for a **constant margin** (5 cm on a 30 × 40 cm sheet: a 20 × 30 cm image); another size gives a **variable margin** (a 24 × 32 cm image: 3 cm on the sides, 4 cm at the top and the bottom). An image as large as the sheet is a full-frame print. These sizes belong to the product, not to the photo nor to the buyer: a print with a margin and a full-frame print are two products. A product that states no size works as before, without a check.
- **F-82** **Framing**: the sheet turns to follow the orientation of the photo. A photo that does not have the proportions of the image is **cropped, with or without a margin**, in the center by default; the image never shrinks to avoid it. The photographer is then **warned that the format does not match**, with the share of the photo that is lost; the warning does not block. The same rule applies to square and panoramic photos.
- **F-83** **Preview in the admin**: for each photo and each product, the photographer sees the sheet, the margin and the crop, and can slide the photo to choose what is cut. A warning also tells when the photo has too few pixels for the size of the image.
- **F-84** **Preview for the buyer**: when a size is chosen on the page of the photo, the visitor sees the sheet as it will be printed, margin and crop included, made from the watermarked web file, with both sizes ("30 × 40 cm, image 20 × 30 cm"). Without JavaScript, the sizes are still displayed.
- **F-85** **File for the lab**: the lab receives a file with the dimensions of the sheet, margin and crop included, with the bleed it asks for. **Nothing is printed in the margin**: the file draws nothing there, rather than white, so that the paper stays as it is. The file is as private as the print file (S-01), and the photographer downloads the same one for an order handled by hand. The server does not decode the photo to make it (F-39). The order keeps the sheet, the image and the crop of the time of purchase. Those of a product or a photo with an edition no longer change once a print is numbered (F-70).

### Master folders *(J13, requested on 30 December 2026)*

A master folder is where the photographer keeps the originals and their exports. There can be several, on disks that are not always plugged in.

**The original is a RAW or a JPEG** (TIFF and PNG too): many photographers have no RAW, and everything below works the same without one (requested on 30 December 2026). The original of a pushed file is, in this order: the file named by the `original` field of the YAML; the RAW of the same name, in the folder of the export or its parent (F-25); an image of the same name in the parent folder, taken at the same second by the same camera; otherwise the pushed file itself, which is then both the original and the export.

- **F-86** **Master folders**: `graphorama master add <name> <folder>` declares a master folder; there can be as many as needed (`master list`, `master remove`). A small hidden folder, `.graphorama/`, at its root holds its identifier, so that a disk is recognized under another name: after a change of mount point, giving the new path is enough. When the identifier is already known, because the folder was copied with its photos, the command asks whether the master folder **moved** or is a **copy**; a copy gets its own identifier. Graphorama writes nothing else there, and never moves, changes or deletes a photo.
- **F-87** **Record of the uploads**: each `push` records the digest of the export, the one of the original, the date, and the master folder and relative path of both files. A file pushed from elsewhere is recorded without a master folder. The photographer can therefore **find the original of any photo online**, even with the disk unplugged: `graphorama where <id|slug>` and the page of the photo in the admin give the disk, the path of the original and of the export, and the date of the last check. **A photo can have several locations** (a NAS and the disk that serves as its copy, for example): all are listed. When the pushed file was taken as the original, it is said so, in case a RAW is elsewhere; the `original` field of the YAML can point to it. Paths and file names are never public.
- **F-88** **No duplicate by accident**: `push` recognizes a photo already online.
  - Same export, same texts: nothing is sent. Same export under another name, without a YAML file: the title online is kept.
  - Identifier added to the YAML afterwards: it is attached to the photo already online.
  - New export of the same original (RAW or JPEG), or same camera, same second and same file number, or another content at the same path of a master folder (a JPEG edited in place, a scan without shooting data): the command **asks** whether to replace the image or to publish a second version (black and white, for example); one answer can cover the whole batch, except when the file number of the photo online is not known, since it could be another shot of the same burst (settled on 30 December 2026). Without a terminal, the photo is not sent, and the message gives the option to add: `--replace` or `--new`.
- **F-89** **`graphorama sync` updates the record, never the gallery** (settled on 30 December 2026). It compares the photos online with the master folders that are plugged in, then corrects the locations: new place of a moved file, further copy, file that is no longer there, photo without a record whose exact export is found. After a move to a NAS, `master add` then `sync` are enough for `where` to give the new place, for one disk or several ones gathered on it. When a disk was copied, `sync` warns about the photos that were not found in the copy, and about those whose place was taken by another file; it always counts, for each disk, the photos online it holds and those without another copy (1 January 2027). It also reports, without acting on it, what `push` would have to send: export or YAML changed since the upload, image missing on the server. A photo whose disks are all unplugged is not checked, which is not an error, and keeps its locations. `sync` goes to the known paths first, then looks for the missing files by name and date, and only computes the digest of those candidates.
- **F-90** **Send again from the master folders**: only `push` changes the gallery. `graphorama push --changed` sends the photos online whose export or YAML changed; the changes made in the admin stay protected (F-31). `graphorama push --missing` **rebuilds the gallery** from the master folders, after the loss of the server or a deletion by mistake: it lists the photos of the record that are no longer online, then sends them after confirmation (settled on 30 December 2026). Neither publishes a photo that was never pushed. For this, `push` and `sync` keep a copy of the record in `.graphorama/` on each master folder plugged in, with the title, caption, tags, series, products and visibility. An unplugged disk is reported and can be handled later. The export must still be there: Graphorama does not develop RAW files, so a photo with only its RAW is listed as to be exported again. A photo pushed straight from its JPEG has nothing to export again. Orders, the register of numbered prints and accounts are not rebuilt: they come from the copy of the server (F-69).
- **Dry run**: `--dry-run`, or `-n`, shows what `push` and `sync` would do, in all their forms, and changes nothing: neither the gallery, nor the record, nor the disks.

Out of scope: the backup of the disks themselves, changes made to the files of the disks, and the publication of a whole master folder.

### Multi-portfolio

- **F-50** Each request is tied to a portfolio by its host name (`Host`). An instance with a single portfolio works without domain configuration.
- **F-51** Every business table carries a `portfolio_id`. No query can read the data of another portfolio (mandatory tests).
- **F-52** *(J8, after self-hosting)* Roles: instance admin, portfolio admin. One account can manage several portfolios. Settled on 24 December 2026: the instance admin opens the admin of every portfolio of the instance, and a portfolio is added with a command on the server, not from the admin. A portfolio admin of a shared instance can remove or reorder the domains of the portfolio, not add one.
- **F-53** *(J8)* `graphorama-server init` command (on the server, next to `user` and `token`: it needs the database) that creates the instance, the first portfolio and the first account.
- **F-54** *(J5, requested on 21 December 2026)* Optional base path: the gallery can live in a subfolder of an existing site (`https://example.com/gallery`) behind a reverse proxy, instead of a dedicated domain name. Set by an environment variable (`BASE_PATH`, empty by default): every link, redirect, static file, cookie (`Path` attribute), Stripe return address, feed, sitemap and email link takes it into account. With several portfolios, each portfolio is still recognized by its host name (F-50). Kept on 26 December 2026, and documented for Caddy and nginx.

### Languages and installation

- **F-55** *(JT, requested on 24 December 2026)* Interface of the gallery and the admin available in French and in English. The language is set per portfolio. The texts entered by the photographer (titles, captions, pages) are not translated.
- **F-56** *(J8)* Installation on a VPS **with a single command**: this is the first installation target. It sets up the application and its database, then creates the first portfolio and the first account (F-53). The installer and the command of the server speak French or English, the language of the site (requested on 28 December 2026). An update only runs an installer that matches the checksum published with its version.
- **F-57** *(J8)* Installation guide in French and in English, for a person who is not a developer. It also covers a server that already runs a web server, and a gallery in a subfolder (F-54). The section on elastic deployment was removed on 26 December 2026: the target is an ordinary server.
- **F-58** *(J8, requested on 24 December 2026)* **Documentation site**, in addition to the README: static pages served from `graphorama.app`, in French and in English, with a full-text search that runs in the browser (no search service). Built with a documentation framework, without an application server, a tracker or a third-party font. The Markdown pages of the site are the only source of the public documentation: the README links to them.
- **F-91** *(requested on 31 December 2026)* **Demonstration site**: with `DEMO_NOTICE=true`, a band at the top of every public page says that the gallery is a demonstration, with a link to `graphorama.app` and one to the installation guide, in the language of the gallery. Off by default, including with the sample photos (`DEMO_CONTENT`): no other installation shows it.
- **F-69** *(requested on 26 December 2026)* **Copy outside the server**: an encrypted copy of the whole server every week, plus one on request, from a button of the admin (*Settings*) and from the CLI (`graphorama backup`). The admin shows the last copy and its result. The application only leaves a request: it runs no command on the machine and never sees the key of the copies.

## 5. Non-functional requirements

### Security and privacy

- **S-01** The originals and the print files are never publicly accessible. The print bucket is private and only readable through signed URLs (valid for ≤ 15 min). A signed upload URL only writes under `uploads/`: publishing moves the files to keys that no upload URL can replace.
- **S-02** Web files without EXIF or GPS. The published technical fields come from the database, not from the file. The server reads the whole file and refuses anything hidden between or after the images.
- **S-03** Admin: password hashed with Argon2id plus TOTP, or a passkey (WebAuthn). *(J8, requested on 25 December 2026)* A lost authenticator app is replaced with a **rescue code**: 6 digits drawn by a command on the server, stored hashed, single use, valid for one hour and 5 tries. It replaces the TOTP code once, never the password, and only opens the page that shows the QR code of a new app. The same page opens from "My account" once the password is typed again. `HttpOnly`, `Secure`, `SameSite=Lax` session cookie, CSRF protection, limited attempts. Each sign-in, and each use of a rescue code, is reported by email to the account when emails are set.
- **S-04** The admin API used by the CLI authenticates with a token of the portfolio, revocable, stored outside the repository.
- **S-05** Headers: strict CSP, HSTS, `X-Content-Type-Options`, `Referrer-Policy`, `Permissions-Policy`.
- **S-06** Stripe and Gelato webhooks: signature verification, idempotent processing. The signature of Gelato (HMAC-SHA256) holds no date: a notification is only a hint, and the order is read again through the API before anything changes.
- **S-07** The secrets of the server only live in environment variables (a file that only the administrator of the server can read). No secret in Git. The secrets kept in the database (authenticator codes, keys of the payment and print accounts) are encrypted with `SECRETS_KEY` (AES-256-GCM); the installer always sets it. Without it, no payment or print key can be saved.
- **S-08** GDPR: no tracking cookie, no banner needed. Only the order data is stored (name, address, email), with a documented retention period. Payment data stays at Stripe.
- **S-09** AI: only a reduced copy (1200 px) without metadata is sent to the provider, never the original nor the print file. The default provider is hosted in France and the key is a secret (S-07). A local provider (Ollama) is possible to send nothing off the machine. The AI is only called by the CLI or the admin, never by a public request.
- **S-10** Custom CSS: it goes through a CSS parser. `@import` and external `url()` are removed, as is anything outside the CSS language, and the CSP stays strict (no script). Only the admins of the portfolio can change it.

### Performance and lightness

- **P-01** Gallery page: less than 100 KB without the images, optional JavaScript (progressive enhancement).
- **P-02** Public pages served with a suitable `Cache-Control`, images served with a long cache (versioned file names).
- **P-03** The cold start of the container and the database is measured in phase 1 (see open question Q-01).

### Quality

- **Q-01** Go, automatic `gofmt`, `go vet` and staticcheck. An architecture test checks the dependencies between layers.
- **Q-02** Unit tests of the core (model, filters, isolation of the portfolios), integration tests of the routes, tests of the image processing of the CLI (no EXIF, watermark present, dimensions).
- **Q-03** Continuous integration on each PR: format, vet, staticcheck, tests (unit and integration), and, when a PR changes their files, build of the container image, startup through `docker compose`, installation on a server and documentation site. The race detector runs on all the code twice a month, on `main`; the PRs skip it on the packages that process images.
- **Q-04** Accessibility: mandatory alternative texts (the title is the fallback), AA contrast, keyboard navigation.
- **Q-05** Externalized interface strings. French only until J5, French and English from JT on (F-55). The code and the CLI are in English before the repository becomes public, except the messages of the installer (F-56); a test checks it.

## 6. Target architecture

```mermaid
flowchart TB
  subgraph computer["Photographer's computer"]
    darktable["darktable, export"] --> cli["graphorama CLI<br/>image and EXIF in Go"]
  end
  subgraph server["Server"]
    proxy["web server (HTTPS)"] --> app["container: Go binary"]
    app --> db[("PostgreSQL")]
    web[("web storage, public")]
    print[("print storage, private")]
  end
  cli --> web
  cli --> print
  cli -->|admin API| proxy
  cli --> archive[("archive, elsewhere<br/>originals, never read")]
  visitors["visitors"] -->|HTML pages| proxy
  visitors -->|photos| web
  app --> services["SMTP server, Stripe, Gelato"]
  print -->|signed URL| lab["lab"]
```

- **Runtime**: a single Go binary (`graphorama-server`), packaged in a minimal container image and run with Docker Compose on a server, behind a web server that handles HTTPS (Caddy with the installer, F-56). The binary also runs alone.
- **CLI**: a second Go binary (`graphorama`), compiled for Windows, macOS and Linux and published in the GitHub releases. Nothing else to install.
- **Database**: PostgreSQL, in a container next to the application or already installed.
- **Storage**: the disk of the server by default, or any S3-compatible service. Three logical locations: `web` (public), `print` (private), `archive` (Glacier class, or a folder).
- **AI (tags)**: `TagSuggester` interface. Default adapter: **Scaleway Generative APIs** (OpenAI-compatible API, hosted in France, Mistral Small or Pixtral vision models). Planned adapters: Ollama (local), then any OpenAI-compatible or Anthropic provider.
- **Email**: any SMTP server, behind a `Mailer` interface.

### Hexagonal architecture (ports and adapters)

![The entry points call the use cases, which contain the business rules and reach outside services only through ports. One adapter plugs each service into its port.](docs/images/layers.svg)

The inbound adapters are the public HTTP, the admin HTTP, the webhooks and the `graphorama` CLI. The outbound ports and their adapters:

| Port | Adapters |
|---|---|
| `PhotoRepository`, `OrderRepository`… | Postgres |
| `FileStore` | local disk, S3 |
| `PaymentProvider` | Stripe, HelloAsso, none |
| `PrintProvider` | Gelato, manual |
| `TagSuggester` | Scaleway GenAI, Ollama, none |
| `Mailer` | SMTP, log |
| `ImageProcessor`, `ExifReader` | pure Go |
| `Clock`, `IdGenerator` | system |

- **Domain** (`internal/domain`): entities and rules (Photo, Tag, Series, Product, Order, Portfolio), without depending on a framework, a database or an SDK.
- **Application** (`internal/app`): one use case per file (`PublishPhoto`, `SuggestTags`, `AcceptSuggestion`, `PlaceOrder`, `HandlePaymentConfirmed`…). The use cases only know the **ports** (Go interfaces, in `internal/app/ports.go`).
- **Adapters** (`internal/adapters/*`): one Go package per integration. Each implements a port and has its own contract tests.
- **Inbound adapters**: the HTTP server and the CLI only translate an input into a use case call, then the result into a view model for the templates.
- **Composition root** (`cmd/*/`): the only place that reads the configuration and picks the adapters. No other file instantiates an adapter.
- **Tests**: each port has an in-memory adapter, used by the tests of the use cases. The real adapters pass the **same suite of contract tests**.

### Optional integrations

Each integration is enabled by configuration (environment variables, then portfolio settings). Without it, the application degrades cleanly:

| Port | Adapters | If absent |
|---|---|---|
| FileStore | local disk, S3 (any compatible service) | Mandatory. Local disk by default. |
| Repositories | PostgreSQL | Mandatory (see Q-02 for SQLite). |
| PaymentProvider | Stripe, HelloAsso (after J8) | No purchase button. "Contact me for a print" form sent by email or visible in the admin. |
| PrintProvider | manual, Gelato | "Manual" by default: the admin is notified of the order. |
| TagSuggester | Scaleway Generative APIs, Ollama | No suggestions. Tags entered by hand. |
| Mailer | SMTP | Notifications go to the log and to the admin. |
| BackupRunner | folder shared with a program of the machine | No button; the nightly copy of the database stays on the server. |
| Archive | S3 Glacier class | `--archive` unavailable; the backup is up to the user. |

- The composition root **validates the configuration on startup** and shows the active integrations. A half-configured integration (a key without its secret, for example) prevents the startup with a clear message.
- The templates receive **capabilities** (`canSell`, `canOrderPrint`, `hasTagSuggestions`…) and only show what is available.
- No Go module of a provider (AWS SDK, pgx, Stripe…) is imported outside its adapter package. The architecture test checks it.

### Target cost

The target is an ordinary server, so the cost is that of the smallest server of a hosting provider (2 GB of memory), plus the domain name (about €12 a year). Optional, paid separately: the cold archive (about €12 a year before tax for 400 GB of originals) and the AI tags (about 2,000 tokens per photo, a few cents for 100 photos). The estimate of 11 December 2026, about €30 a year, was for a serverless deployment that is no longer the target.

## 7. Recommended technical stack

| Need | Choice | Why |
|---|---|---|
| Language | Go (latest stable version), a single module | Readable, compiled, one binary without dependencies for the server and the CLI (chosen on 12 December 2026). |
| Web | `net/http` and `html/template` from the standard library | No dependency, automatic HTML escaping. |
| Interactivity | HTML first, htmx or a few islands if needed | Lightness (P-01). |
| Database | PostgreSQL + pgx, handwritten SQL, embedded `.sql` migrations applied on startup | Readable, no ORM, portable. |
| Images | Pure Go (`golang.org/x/image/draw`, `image/jpeg`); in the browser for F-39 | No system library. No color profile management: sRGB exports required. |
| EXIF | Pure Go library to read EXIF | Reads the technical fields, without an external tool. |
| S3 | AWS SDK for Go v2 | Standard, works with every S3 provider. |
| Payment | Stripe Checkout + webhooks | No card data on our side. |
| Printing | Gelato API (J6) | No subscription, printing in France at Gelato. |
| AI (tags) | OpenAI-compatible HTTP client pointed at Scaleway Generative APIs, JSON output validated by a schema | Standard API, data in France, replaceable provider. |
| Tests | `go test`, testcontainers-go (PostgreSQL, S3) | Fast, real database and storage in integration. |
| Repository and CI | GitHub, GitHub Actions, protection of the `main` branch, Dependabot | Mandatory PRs, green CI before merging. |
| Deployment | Container image, Docker Compose, Caddy | Standard on any server. |

## 8. Data model (first version)

```
portfolio(id, slug, name, hostnames[], settings jsonb, created_at)
user(id, email, password_hash, totp_secret?, created_at)
membership(user_id, portfolio_id, role: 'instance_admin'|'portfolio_admin')
api_token(id, portfolio_id, hash, label, created_at, revoked_at?)
series(id, portfolio_id, slug, title, description_md, position)
tag(id, portfolio_id, slug, label)
artist(id, portfolio_id, name, address jsonb, is_default)
photo(id, portfolio_id, artist_id?, source_hash, slug, title, caption_md, taken_at,
      camera, lens, focal_mm, aperture, shutter, iso,
      width, height, web_key_prefix, print_key?, clean_key?, status: 'draft'|'published'|'hidden',
      featured, position, created_at, updated_at)
photo_series(photo_id, series_id, position)          -- F-10: several series per photo
photo_tag(photo_id, tag_id, source: 'manual'|'ai', accepted_at)
tag_suggestion(id, portfolio_id, photo_id, label, existing_tag_id?, confidence, provider, model,
               status: 'pending'|'accepted'|'rejected', created_at, decided_at?)
product(id, portfolio_id, kind: 'print'|'object'|'book', label, provider: 'manual'|'gelato'|'lulu',
        provider_ref?, price_cents, currency, active, shipping_group_id?, shipping_first_cents?, shipping_extra_cents?)
shipping_group(id, portfolio_id, name, first_cents, extra_cents, from_cents, from_price_cents)
photo_product(photo_id, product_id)
master_folder(id, portfolio_id, name, created_at)    -- F-86: its id is also in .graphorama/
photo_source(photo_id, portfolio_id, export_digest, original_digest, pushed_at)   -- F-87, never public
photo_location(photo_id, portfolio_id, kind: 'export'|'original', master_folder_id?, path, checked_at?)   -- F-87, several per photo, never public
book(id, portfolio_id, product_id, slug, title, description_md, published, pictures jsonb,
     file_key?, file_name, file_bytes, file_pages, created_at, updated_at)
order(id, portfolio_id, photo_id, product_id, quantity, amount_cents, shipping_cents, currency,
      payment_provider, payment_ref, customer_name, customer_email, shipping_address jsonb,
      status: 'paid'|'sent_to_lab'|'shipped'|'cancelled', print_provider_ref?, tracking_token, created_at)
payment_account(id, portfolio_id, provider, secret_key, webhook_secret, endpoint_ref, key_hint,
                test_mode, created_at, retired_at?)
print_account(portfolio_id, provider, api_key, webhook_secret, key_hint, draft, created_at)
edition(id, portfolio_id, photo_id, product_id, size, signed, created_at, closed_at?)
edition_copy(id, portfolio_id, edition_id, number, proof, status: 'held'|'released'|'destroyed'|'replaced',
             order_id?, test, holder, note, assigned_at, signed_at?, ended_at?)
print_job(portfolio_id, order_id, provider, provider_ref, state, provider_state, shipments jsonb,
          problem, attempts, claimed_at?, updated_at)
```

Each business table carries `portfolio_id`, and unique indexes are prefixed with `portfolio_id` (for example `unique(portfolio_id, slug)`).

## 9. Routes

**Public** (portfolio resolved by the host): `GET /`, `/series/:slug`, `/tags/:slug`, `/photos/:slug`, `/books`, `/books/:slug`, `/about`, `/contact`, `/cart`, `/feed.xml`, `/sitemap.xml`, `POST /checkout` (creates the Stripe session, then redirects), `/thanks`, `/orders/:token` (page of the buyer, F-46).

**Webhooks**: `POST /webhooks/stripe` (account of the environment), `POST /webhooks/stripe/:portfolio/:account`, `POST /webhooks/gelato/:portfolio` (signed with the secret of the portfolio).

**Admin (HTML)**: `/admin/login`, `/admin/photos`, `/admin/photos/:id`, `/admin/series`, `/admin/tags`, `/admin/products`, `/admin/shipping`, `/admin/orders`, `/admin/settings`, `/admin/payment`, `/admin/printing`.

**Admin API (JSON, S-04 token, used by the CLI)**: `POST /api/photos` (idempotent creation or update), `GET`, `PATCH` and `DELETE /api/photos/:id` (identifier or slug), `GET /api/photos`, `POST /api/uploads/presign` (signed upload URLs to `web` and `print`), `POST /api/photos/:id/suggestions` (saves the suggestions of the CLI, pending or decided in the terminal) and `GET /api/photos/:id/suggestions`, `GET /api/tags` (vocabulary of the portfolio, passed on to the model), `GET /api/portfolio` (name and watermark), `GET` and `POST /api/backup` (last copy outside the server, new copy, F-69). The token must belong to the portfolio served by the host name. With local storage, the presigned URLs point to `PUT /uploads/web|print/…` (HMAC signature, 15 min). Tokens are managed in the admin, or with `graphorama-server token create|list|revoke`.

**Admin, suggestions**: `/admin/suggestions` (F-36 review queue).

The CLI sends the files with presigned URLs. With S3 storage, they go **directly** to the bucket and never through the container.

## 10. Main flows

**Publication.** `graphorama push photo.jpg` → reading of the EXIF → generation of the three watermarked sizes without metadata, and of the print file if the photo is for sale → tag suggestions by AI from the 1200 px size and the existing vocabulary (F-27) → review in the terminal with `--review` → `POST /api/uploads/presign` → direct upload to S3 → `POST /api/photos` (approved tags) and `POST /api/photos/:id/suggestions` (pending suggestions) → photo published.

**Order, phase 1.** Photo page → choice of the product → `POST /checkout` → Stripe Checkout → `checkout.session.completed` webhook → order with the `paid` status → email to the admin with a link to the order in the admin, which creates the signed link on click → the photographer orders from the lab and moves the order to the `sent_to_lab` status, then `shipped`.

**Order with automatic printing (J6).** As above, but the webhook calls `PrintProvider.createOrder()` (Gelato) with the signed link. The Gelato webhook updates the status. No link is sent by email; the admin's email only goes to the order tracking address, if it is set.

## 11. Layout of the repository

A single Go module (`go.mod`), without a workspace or published sub-packages.

```
cmd/server/             graphorama-server binary: composition root of the server
cmd/graphorama/         graphorama binary: CLI (push, suggest, list, hide, delete), milestone J2
internal/domain/        entities and business rules, standard library only
internal/app/           ports (ports.go) and use cases, one file per use case
internal/app/memory/    in-memory adapters, for the tests and for starting without dependencies
internal/contracttest/  suites of contract tests, one per port
internal/adapters/      one package per integration: postgres, s3store, localfs, system, then stripe,
                        gelato, smtp, openai, imaging, exif
internal/adapters/postgres/migrations/   numbered SQL migrations, embedded in the binary
internal/config/        reads and validates the environment variables
internal/web/           inbound HTTP adapter: routes, security headers, view models
internal/archtest/      architecture test (dependencies between layers) and language test
themes/default/         default theme: html/template templates, CSS tokens, style sheets, translations
.github/                GitHub Actions workflows (CI, image build), Dependabot
Dockerfile  compose.yaml   container image and local environment
docs/                   documentation site (F-58): Markdown pages in English and in French
SPEC.md  CLAUDE.md  LICENSE (AGPL-3.0)  README.md  README.fr.md
```

## 12. Milestones and acceptance criteria

The milestones follow the order of the table. J8 moved ahead of J6 and J7 on 24 December 2026; the numbers have not changed, to keep the existing references. On 27 December 2026, the public opening came first and J7 was skipped; it was started again on 28 December 2026.

| Milestone | Content | Done when… |
|---|---|---|
| J0, foundation | GitHub repository, Go module, GitHub Actions CI, schema, S3 and Postgres adapters, Dockerfile | `docker compose up` starts the app and a local database; the CI passes on a PR. |
| J1, gallery and default theme | F-01 to F-09, F-60, F-61, F-64 | 20 test photos are displayed, the tag filter works, Lighthouse ≥ 90 in performance and accessibility. Changing a CSS variable of the theme changes the rendering without touching the code. |
| J2, publication and AI tags | F-10, F-20 to F-29, S-09 | `graphorama push` publishes a photo in less than 30 s without redeploying; a test checks that web files have no EXIF or GPS. On 20 test photos, the suggestions reuse existing tags when they fit, and a simulated outage of the provider does not prevent the publication. |
| J3, admin, tags and appearance | F-30 to F-38, F-62, F-63, S-03, S-04, S-10 | The photographer changes tags, series and prices from the browser and reviews the pending suggestions (one by one or by threshold); no AI tag is publicly visible before approval; the photographer changes the layout and adds custom CSS from the admin; the authentication tests pass. |
| J4, manual sales | F-40 to F-42, S-06 | A purchase in Stripe test mode creates an order and sends the email to the admin; its link leads to the order, from which the print file is downloaded through a signed link created on click. |
| J5, going online | Deployment under its own domain name, S-05 headers, F-54 (subfolder), order emails through an SMTP mailbox (SPF, DKIM, DMARC) | About 100 photos are online; the cost and the cold start are measured over two weeks. |
| JT, translation | F-55, code and CLI in English, public documentation in English and in French, `SPEC.md` and `CLAUDE.md` in English | No French text is left in the code or in the output of the CLI, apart from the interface translations; changing the language of a portfolio changes its gallery and its admin. Precondition for making the repository public. |
| J8, self-hosting | First F-39, F-53, F-56 to F-58, F-65 to F-68; then sharing an instance, F-50 to F-52 | The pilot, who is not a developer, installs their instance on a VPS by following the guide, publishes their photos from the admin and customizes the look of their site, without help. The documentation site answers on `https://graphorama.app` and its search finds a page in both languages. Then a second portfolio, with its domain and its accounts, runs isolated on the same instance. |
| J6, Gelato | First F-47 (prerequisite of J6); then F-43, F-45, F-46 | On a shared instance, a test purchase on each of two portfolios is paid to its own Stripe account. A test order is created at Gelato without intervention; the buyer follows its state and its shipping through a unique link, without access to any file. |
| JO, public opening | Public repository without the deployment of any particular site nor its secrets, protected `main`, version 1.0.0, `graphorama.app` | Someone without access to the private repository installs Graphorama on an empty server with the command of the guide. |
| J7, photo books | F-44, F-77, F-79 | A visitor buys a book and a print in one cart, in test mode. The book is created at the lab as a draft without intervention, with its number of pages; the PDF stays unreachable for the visitor. |
| J10, limited editions | F-70 to F-76 | On the test site, an artist creates an edition of 3 prints. Two simultaneous purchases of the last print give a single sale. The register shows the 3 numbers, one of them sold outside the site, and the size is shown as sold out while a free size of the same photo is still for sale. |
| J11, prints with a margin *(after the test print)* | F-81 to F-85 | A photo in 3:4 is offered as a 20 × 30 cm image on a 30 × 40 cm sheet: the admin announces the 11 % that are cropped, the crop can be moved, and the buyer sees the same framing before paying. A 24 × 32 cm image on the same sheet is not cropped, and a photo in 2:3 sold full frame on this sheet gives the same warning. The draft created at Gelato shows a centered image, the right colors and an empty margin. An existing product without a stated size still sends the same file. |
| J12, composing a book *(planned, no date)* | F-78 | From a series, the photographer composes a book with texts in the admin, and puts it on sale without another tool. |
| J13, master folders | F-86 to F-90 | Pushing the same photo again (same file, renamed, exported again, metadata edited, identifier added afterwards) creates no duplicate, except a second version asked for. After a copy of a master folder to another place, `master add` then `sync` give the new location in `graphorama where` and in the admin, keep the old one if it is still there, and leave the gallery as it was. With a disk unplugged, its photos are marked as not checked and `where` still gives their location. With `-n`, nothing changes anywhere. On an empty gallery, `push --missing` puts the photos back with their texts, tags and series. The same checks pass with a folder of JPEG files only, without any RAW. A test checks that no path or file name appears on the public pages. |

The estimates of the study of 11 December 2026: about 45 to 55 h for J0 to J5, plus 6 to 10 h for the AI tags (J2 and J3), 8 to 12 h for J6, 15 to 25 h for J8. The one for J8 predates the scope of 24 December 2026, and JT is not estimated: to be redone.

## 13. Open questions

- **Q-01 Cold start.** The container and the database scaled to zero can add a few seconds to the first visit. Options: accept it in phase 1, keep a minimum instance running (cost to be worked out), or generate the public pages as static HTML in the Object Storage on each change ("render on write", without redeploying, the container only serving the admin and the payments). **Recommendation**: measure in J5, keep render on write as an option.
- **Q-02 Database for small installations.** Should SQLite also be supported, for community hosting providers without PostgreSQL? It simplifies the installation, but means maintaining two dialects.
- **Q-03 Cart**: settled on 21 December 2026, **yes**: several prints per order, from J4 on (F-40).
- **Q-04 Prices.** Fixed prices per product, or a margin applied to the cost of the lab?
- **Q-05 Name of the software and the repository**: settled on 12 December 2026, **Graphorama** (photographer + -rama; `graphorama` repository).
- **Q-06 HelloAsso.** Check whether its payment API suits print sales by an association. Postponed until after J8 (24 December 2026).
- **Q-08 Tag vocabulary.** Free tags, or a closed list (places, subjects, techniques) that the AI cannot extend without approval? Language of the tags: French only? **Recommendation**: free at first, the AI favoring what exists, with a review of the vocabulary after the first 100 photos.
- **Q-07 Legal framework.** VAT, legal notice, terms of sale, right of withdrawal for customized products: to be handled before opening sales widely.
- **Q-09 Sharing an instance between several portfolios**: settled on 24 December 2026, **in J8, at the end**, after self-hosting (F-50 to F-52).
- **Q-10 Order tracking for the buyer (F-46)**: settled on 24 December 2026, **moved from J8 to J6**, with the shipping tracking of Gelato.
- **Q-11 Lab for the books**: settled on 28 December 2026, **Gelato, softcover and hardcover**. Its quotes for a delivery in France come from France for softcover books and from Germany for hardcover ones.
- **Q-12 Prints with a margin (F-81, F-85).** Two points wait for tests. The smallest margin allowed: a cut off by 1 or 2 mm shows more on a thin margin, to be judged on the test print with a 2 cm margin. The format of the file: in a one-page PDF that embeds the JPEG as it is, the margin is simply left empty and the server stays light; a JPEG has no transparency, so its margin would be white. But Gelato advises sRGB images for posters, and does not document what it does with an empty or transparent area: the colors, the framing and the margin are to be checked on a draft, then on paper. **Recommendation**: PDF if the test is good, otherwise a file composed by the browser or the CLI, in PNG if Gelato keeps the transparency, in JPEG with a white margin if not.

## 14. Glossary

- **Portfolio**: a publication space (a photographer or an association), with its domain. Equivalent to a "tenant".
- **Web file**: compressed, watermarked JPEG, without metadata, public.
- **Print file**: full-definition JPEG without a watermark, private, read by the lab through a signed URL.
- **Original**: RAW and XMP, or JPEG for a photographer without RAW files, in a master folder (F-86) and in cold archive, never read by the application.
