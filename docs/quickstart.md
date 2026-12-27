# Quick start

[Français](fr/quickstart.md)

There are two ways to start: try Graphorama on your computer to see whether you like it, or put your
gallery online straight away.

## Try it on your computer

You need [Docker](https://docs.docker.com/get-started/get-docker/) and Git. Type these lines in a terminal:

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
docker compose up --build
```

After a few minutes, open <http://localhost:8080>: the gallery is there, with 20 sample photos. Nothing
is put online.

To open the administration as well, create an account from a second terminal, in the same folder:

```sh
docker compose exec app graphorama-server user create you@example.com
```

The command shows a **password** and a **QR code**, only once. Scan the QR code with an authenticator
app, then sign in on <http://localhost:8080/admin>.

To stop, press `Ctrl+C`. To erase everything: `docker compose down --volumes`.

## Put your gallery online

You need a Debian or Ubuntu server and a domain name that points to it. On the server, one command
installs everything:

```sh
curl -fsSL https://graphorama.app/install.sh | sudo bash
```

It asks for the domain name, the name of the site, your email address and the language, then shows your
password and a QR code. Your site answers in `https`, ready for your first photos.

Never rented a server? [The installation guide](install.md) takes it step by step, from the rental to the
first photo.

## Next

- [Publish and organize your photos](admin.md)
- [Change the look](themes.md)
- [Sell prints](sales.md)
- [All the guides](guides.md)
