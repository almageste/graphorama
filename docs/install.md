# Install your gallery on a server

[Français](fr/install.md)

This guide puts your gallery online at your own address, for example `photos.example.com`, with one
command. No programming is needed: count half an hour, most of it spent waiting for the provider and
the domain name.

## What you need

- **A server** (often called VPS), rented by the month from any hosting provider. The smallest one
  with 2 GB of memory is enough to start. Choose **Ubuntu** or **Debian** as the system, and leave the server to
  Graphorama alone;
- **disk space** for your photos: each photo online takes about 1 MB, plus the print file if you
  sell prints;
- **a domain name**, such as `example.com`, bought from any registrar;
- **a phone** with an authenticator app: Aegis, FreeOTP, Google Authenticator, 1Password… It gives
  the codes that protect your administration.

## 1. Rent the server

Order the server, with Ubuntu or Debian. The provider then shows, on its site or by email:

- the **IP address** of the server: four numbers such as `203.0.113.10`;
- the **user name**: often `root`, `ubuntu` or `debian`;
- the **password**, unless you gave a key.

If the provider offers a firewall, let ports **22**, **80** and **443** through.

## 2. Point the domain name to the server

On the site of your registrar, open the DNS records of the domain and add one:

| Type | Name | Value |
| --- | --- | --- |
| `A` | `photos` | the IP address of the server |

This gives `photos.example.com`. To use `example.com` itself, the name is `@`. If an `A` or `AAAA` record
with the same name already exists, replace it. The change takes from a few minutes to a few hours.

## 3. Connect to the server

Open the **Terminal** application (on Windows: *Windows PowerShell*), then type this line with your user
name and your IP address:

```sh
ssh ubuntu@203.0.113.10
```

Answer `yes` to the question about the authenticity of the server, then type the password. Nothing
shows while you type it: this is normal.

## 4. Install

Copy this line, paste it into the terminal and press Enter:

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

It asks four questions: the language, the domain name, the name of the site and your email address.
A name written `Lou Martin · Photographs` shows "Photographs" as a subtitle.

A few minutes later, it shows your **password** and a **QR code**. They are shown **only once**:

1. save the password in a password manager;
2. scan the QR code with the authenticator app.

:::tip
The site answers in `https` right away: the certificate is obtained, then renewed, without you.
:::

### Check the installer first

This step is optional. The line above trusts the site it downloads from. To check the file before you run
it, download it from GitHub with its checksum, then run it only if the third line answers
`install.sh: OK`:

```sh
curl -fsSLO https://github.com/almageste/graphorama/releases/latest/download/install.sh
curl -fsSLO https://github.com/almageste/graphorama/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS
sudo bash install.sh
```

With the [GitHub command line](https://cli.github.com), you can also check that the file was built by
this project: `gh attestation verify install.sh --repo almageste/graphorama`.

The updates that follow check the checksum by themselves.

## 5. Sign in

Open `https://photos.example.com/admin` in your browser, with your own domain name. Type your email
address and the password, then the 6-digit code of the app.

![The photos in the administration](images/admin-photos.webp)

## 6. Publish your first photos

1. Open **Upload** and drop your photos on the page.
2. Give them titles, choose or create a series.
3. Press **Publish**. Your browser prepares the images: the originals stay on your computer, and the
   place where the photo was taken is never sent.

[More about uploading photos](admin.md#upload-photos)

## 7. Make it yours

Open **Appearance**: choose a style, then adjust the colors, the fonts, the logo and the texts of the home
page. The preview shows the result at once, and your visitors see nothing until you press **Publish**.

![The appearance editor](images/appearance.webp)

[More about the appearance](themes.md)

In **Settings**, write your *About* and *Contact* pages, and choose the text, the place and the
size of the [watermark](admin.md#watermark) for your next photos.

## And then

- [Update, back up and restore](maintain.md): two commands to know.
- [Sell prints](sales.md), if you want to.
- [Add another site](portfolios.md) on the same server.
- [Keep a page of your own](proxy.md) at the root of the domain, with the gallery in a subfolder.

## If something goes wrong

**"does not point to any server yet"**: the DNS record is missing or not known everywhere yet. Check it at
your registrar, wait, then run the command again.

**"does not answer yet"** at the end: most often, ports 80 and 443 are closed in the firewall of the
provider. Open them: the certificate is requested again by itself, within a few minutes.

**"another web server already uses port 80 or 443"**: the server already runs a site. The
installer needs both ports: use another server, or [run the gallery behind the web server you have](proxy.md).

**"Docker is missing"**: the system is neither Debian nor Ubuntu. Reinstall the server with one of
them, or install Docker with its Compose plugin yourself.

**The phone is lost**: on the server, `sudo graphorama-server user unlock` followed by your email
address gives a rescue code. If the password is lost too, put `-new-password` before the address. See
[Lost phone, forgotten password](admin.md#lost-phone-forgotten-password).

**For anything else**, `sudo graphorama-server status` says what runs, and `sudo graphorama-server logs`
shows the latest messages. Attach them to an
[issue on GitHub](https://github.com/almageste/graphorama/issues), without your password.
