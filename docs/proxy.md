# Behind your own web server, or in a subfolder

[Français](fr/proxy.md)

The [installation with one command](install.md) gives the whole domain name to the gallery. This page
covers two other cases:

- you want [a page of your own at the root](#a-page-at-the-root-the-gallery-in-a-subfolder) of the
  domain and the gallery in a subfolder, such as `example.com/gallery`;
- [the server already runs a web server](#behind-a-web-server-already-there), Caddy or nginx.

Both ask you to edit files on the server.

## How the subfolder works

`BASE_PATH=/gallery` tells Graphorama where it lives. It then writes that prefix by itself in its links,
redirects, cookies, emails and payment addresses.

The web server in front has two things to respect:

- **pass on the full address**, `/gallery/photos/lake` and not `/photos/lake`. Removing the prefix gives
  a page "not found": the web server has nothing to rewrite;
- **pass on the domain name** asked by the visitor (`Host` header), which Graphorama uses to find the site.

The gallery also tells browsers to only use `https` for this domain and its subdomains (HSTS, for a year):
check that your other sites on `*.example.com` answer in `https`.

Choose the subfolder before you publish: changing it later breaks the links already shared.

## A page at the root, the gallery in a subfolder

Start with the [installation with one command](install.md). Caddy, the web server it installs, will
also serve your page. Everything happens in `/opt/graphorama`, as administrator (`sudo -i`).

1. Put your page in `/opt/graphorama/page`, with its `index.html`.
2. Add this line to `/opt/graphorama/settings.env`:

   ```sh
   BASE_PATH=/gallery
   ```

3. Create `/opt/graphorama/Caddyfile.site`:

   ```txt
   {$SITE_DOMAIN} {
   	encode zstd gzip
   	@gallery path /gallery /gallery/* /healthz
   	handle @gallery {
   		reverse_proxy app:8080
   	}
   	handle {
   		root * /srv/page
   		file_server
   	}
   }
   ```

   `/healthz` stays: the updates use it to check that the site answers.
4. Create `/opt/graphorama/compose.override.yaml`. The updates never touch this file:

   ```yaml
   services:
     web:
       volumes:
         - ./Caddyfile.site:/etc/caddy/Caddyfile:ro
         - ./page:/srv/page:ro
   ```

5. Apply:

   ```sh
   graphorama-server restart
   ```

The gallery answers at `https://example.com/gallery/`, its administration at
`https://example.com/gallery/admin`, and your page at `https://example.com/`. If you change
`Caddyfile.site` later, run `docker restart graphorama-web-1`.

This file only knows one domain name: to add [other sites](portfolios.md) to the server, write a block for
each of them.

## Behind a web server already there

The installer needs ports 80 and 443, so it refuses a server where they are taken. Run Graphorama with
Docker Compose instead: it only listens on the server itself, and your web server brings the visitors to it.
You also take care of the updates and the backups.

### 1. Start Graphorama

In a new folder, for example `/opt/graphorama`, create `compose.yaml`:

```yaml
services:
  db:
    image: postgres:18-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: graphorama
      POSTGRES_PASSWORD: ${DB_PASSWORD}
      POSTGRES_DB: graphorama
    volumes:
      - ./db:/var/lib/postgresql
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U graphorama -d graphorama -h 127.0.0.1"]
      interval: 3s
      retries: 40
  app:
    image: ghcr.io/almageste/graphorama:latest
    restart: unless-stopped
    depends_on:
      db: { condition: service_healthy }
    env_file: [settings.env]
    environment:
      DATABASE_URL: postgres://graphorama:${DB_PASSWORD}@db:5432/graphorama
    ports: ["127.0.0.1:8080:8080"]
    volumes:
      - ./files:/data
```

Then, in the same folder, as administrator, with your own domain name:

```sh
umask 077
echo "DB_PASSWORD=$(openssl rand -hex 32)" > .env
cat > settings.env <<EOF
PUBLIC_BASE_URL=https://example.com
BASE_PATH=/gallery
BEHIND_PROXY=true
FILE_SIGNING_SECRET=$(openssl rand -hex 32)
SECRETS_KEY=$(openssl rand -hex 32)
EOF
mkdir files && chown 65532:65532 files

docker compose run --rm app init -name "Lou Martin · Photographs" -email lou@example.com -hostname example.com
docker compose up -d
```

`init` shows the password and the QR code of your account, only once. For a gallery that has a domain name to
itself, such as `photos.example.com`, leave out the `BASE_PATH` line.

`BEHIND_PROXY=true` reads the address of each visitor in the `X-Forwarded-For` header, to limit the sign-in
attempts per visitor. Never set it on a server that visitors reach directly: they could forge the header.

### 2. Plug in your web server

**Caddy** sends the right headers by itself. In the block of your site:

```txt
example.com {
	@gallery path /gallery /gallery/*
	handle @gallery {
		reverse_proxy 127.0.0.1:8080
	}
	handle {
		root * /var/www/html
		file_server
	}
}
```

**nginx** needs a few more lines, in the `server` block of your site, the one that serves `https`:

```nginx
location /gallery/ {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    client_max_body_size 1g;
}
```

- No path nor `/` after `8080`: nginx would remove the prefix.
- `client_max_body_size` lets the photos and the PDF of a book through: nginx stops at 1 MB otherwise.

For a gallery that has a domain name to itself, write `location /` instead.

### 3. Check

Reload your web server, then open `https://example.com/gallery/`. Sign in at `/gallery/admin` and publish
a photo: this goes through the links, the cookies and the size limit at once.

### Update and back up

```sh
docker compose pull && docker compose up -d
```

Before an update, and every night, save the database, the `files` folder and the two settings files, then copy
them to another machine:

```sh
docker compose exec -T db pg_dump -U graphorama -Fc graphorama > database.dump
tar -cf graphorama.tar database.dump files settings.env .env
```

## The addresses that change with a subfolder

| Where | Address |
| --- | --- |
| Administration | `https://example.com/gallery/admin` |
| [Command line](cli.md) (`GRAPHORAMA_URL`) | `https://example.com/gallery` |
| [Stripe webhook](sales.md) | `https://example.com/gallery/webhooks/stripe` |
