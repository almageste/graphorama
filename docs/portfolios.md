# Several sites on one server

[Français](fr/portfolios.md)

One installation can hold several galleries: yours, that of a relative, those of the members of an
association. Each one has its own domain name, accounts, photos, look and language. Nothing of one
gallery shows in another.

These commands are for a gallery [installed with one command](install.md). Type them on the server.
For any other installation, use the same commands without `sudo`, where `DATABASE_URL` is set.

## Add a site

1. Point the new domain name to the server, as for [the first one](install.md).
2. On the server:

```sh
sudo graphorama-server portfolio create -name "Photo Club" -hostname club.example.org -email club@example.org -language en
```

The command shows the password and the QR code of the new account, **only once**: hand them over
privately. If the address already has an account on this server, it keeps its password and now manages both
sites.

3. Open `https://club.example.org`. The HTTPS certificate is requested at this first visit: it can
   take a few seconds.

Each site signs in at its own address, for example `https://club.example.org/admin`.

If the command answers that the first site **has no domain name yet**, give it one: on its own, it
answers on every address, which is no longer possible with two.

```sh
sudo graphorama-server portfolio domain portfolio photos.example.com
```

## Who has access to what

| Role | Access |
| --- | --- |
| Portfolio admin | the sites their account was added to |
| Instance admin | every site of the server, with the same account |

The account created by the installation is an instance admin; those of the sites you add are portfolio
admins. Adding a site, and choosing who manages it, is done on the server only.

```sh
sudo graphorama-server portfolio list
sudo graphorama-server user list -portfolio club-example-org
sudo graphorama-server user create -portfolio club-example-org someone@example.org
sudo graphorama-server user revoke -portfolio club-example-org someone@example.org
```

`revoke` withdraws the access to one site at once, and revokes the API tokens the account created there. It is refused for an instance admin, whose role opens
every site anyway, and for the last one of the server. `user delete` deletes the account from the whole
server.

## Change a domain name

In *Settings* of the site, or on the server. The command replaces the whole list; the first name is the
main address. On a server with several sites, the *Settings* page only lets the instance admin add a name; a
portfolio admin can still remove one or change their order.

```sh
sudo graphorama-server portfolio domain club-example-org www.club.example.org club.example.org
```

## Delete a site

For a site created by mistake, or closed:

```sh
sudo graphorama-server portfolio delete club-example-org
```

The site must no longer hold any photo: delete them first in its administration. A site with orders is
kept, and so is the only site of a server. There is no way back, except a backup.

## What the sites share

- **The server**: its disk, its updates, its backups. A restoration puts every site back.
- **The delivery countries** of the prints.
- **The sending address** of the emails.

**Payments are not shared**: each site is paid on its own Stripe account, connected in its *Payment* page.
An account set on the server with `STRIPE_SECRET_KEY` only serves the first site. See
[Sell prints](sales.md#connect-your-stripe-account).

With images in S3 buckets, allow each domain name to send files to them: see
[Upload photos](admin.md#upload-photos).
