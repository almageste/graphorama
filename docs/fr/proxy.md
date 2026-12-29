# Derrière votre propre serveur web, ou dans un sous-dossier

[English](../proxy.md)

L'[installation en une commande](install.md) donne tout le nom de domaine à la galerie. Cette page
traite deux autres cas :

- vous voulez [une page à vous à la racine](#une-page-à-la-racine-la-galerie-dans-un-sous-dossier) du
  domaine et la galerie dans un sous-dossier, comme `exemple.fr/gallery` ;
- [le serveur a déjà un serveur web](#derrière-un-serveur-web-déjà-en-place), Caddy ou nginx.

Dans les deux cas, il faut modifier des fichiers sur le serveur.

## Comment marche le sous-dossier

`BASE_PATH=/gallery` dit à Graphorama où il se trouve. Il écrit ensuite ce préfixe lui-même dans ses
liens, ses redirections, ses cookies, ses e-mails et ses adresses de paiement.

Le serveur web placé devant doit respecter deux choses :

- **transmettre l'adresse entière**, `/gallery/photos/lac` et non `/photos/lac`. Retirer le préfixe donne
  une page introuvable : le serveur web n'a rien à réécrire ;
- **transmettre le nom de domaine** demandé par le visiteur (en-tête `Host`), qui sert à Graphorama pour
  trouver le site.

La galerie demande aussi aux navigateurs de n'utiliser que `https` pour ce domaine et ses sous-domaines
(HSTS, pendant un an) : vérifiez que vos autres sites sur `*.exemple.fr` répondent en `https`.

Choisissez le sous-dossier avant de publier : le changer plus tard casse les liens déjà partagés.

## Une page à la racine, la galerie dans un sous-dossier

Commencez par l'[installation en une commande](install.md). Caddy, le serveur web qu'elle installe,
servira aussi votre page. Tout se passe dans `/opt/graphorama`, en administrateur (`sudo -i`).

1. Mettez votre page dans `/opt/graphorama/page`, avec son `index.html`.
2. Ajoutez cette ligne à `/opt/graphorama/settings.env` :

   ```sh
   BASE_PATH=/gallery
   ```

3. Créez `/opt/graphorama/Caddyfile.site` :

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

   Gardez `/healthz` : les mises à jour s'en servent pour vérifier que le site répond.
4. Créez `/opt/graphorama/compose.override.yaml`. Les mises à jour ne touchent jamais à ce fichier :

   ```yaml
   services:
     web:
       volumes:
         - ./Caddyfile.site:/etc/caddy/Caddyfile:ro
         - ./page:/srv/page:ro
   ```

5. Appliquez :

   ```sh
   graphorama-server restart
   ```

La galerie répond sur `https://exemple.fr/gallery/`, son administration sur
`https://exemple.fr/gallery/admin`, et votre page sur `https://exemple.fr/`. Si vous modifiez
`Caddyfile.site` plus tard, lancez `docker restart graphorama-web-1`.

Ce fichier ne connaît qu'un nom de domaine : pour ajouter [d'autres sites](portfolios.md) au serveur,
écrivez un bloc pour chacun.

## Derrière un serveur web déjà en place

L'installateur a besoin des ports 80 et 443 : il refuse donc un serveur où ils sont pris. Lancez plutôt
Graphorama avec Docker Compose : il n'écoute que sur le serveur lui-même, et votre serveur web lui
amène les visiteurs. Les mises à jour et les sauvegardes sont alors à votre charge.

### 1. Lancer Graphorama

Dans un nouveau dossier, par exemple `/opt/graphorama`, créez `compose.yaml` :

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

Puis, dans le même dossier, en administrateur, avec votre nom de domaine :

```sh
umask 077
echo "DB_PASSWORD=$(openssl rand -hex 32)" > .env
cat > settings.env <<EOF
PUBLIC_BASE_URL=https://exemple.fr
BASE_PATH=/gallery
BEHIND_PROXY=true
FILE_SIGNING_SECRET=$(openssl rand -hex 32)
SECRETS_KEY=$(openssl rand -hex 32)
EOF
mkdir files && chown 65532:65532 files

docker compose run --rm app init -name "Lou Martin · Photographies" -email lou@exemple.fr -language fr -hostname exemple.fr
docker compose up -d
```

`init` affiche le mot de passe et le QR code de votre compte, une seule fois. Pour une galerie qui a un nom
de domaine à elle, comme `photos.exemple.fr`, retirez la ligne `BASE_PATH`.

`BEHIND_PROXY=true` lit l'adresse de chaque visiteur dans l'en-tête `X-Forwarded-For`, pour limiter les
essais de connexion par visiteur. Ne le mettez jamais sur un serveur que les visiteurs atteignent
directement : ils pourraient falsifier l'en-tête.

### 2. Brancher votre serveur web

**Caddy** envoie de lui-même les bons en-têtes. Dans le bloc de votre site :

```txt
exemple.fr {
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

**nginx** demande quelques lignes de plus, dans le bloc `server` de votre site, celui qui sert le `https` :

```nginx
location /gallery/ {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    client_max_body_size 1g;
}
```

- Ni chemin ni `/` après `8080` : nginx retirerait le préfixe.
- `client_max_body_size` laisse passer les photos et le PDF d'un livre : sans lui, nginx s'arrête à 1 Mo.

Pour une galerie qui a un nom de domaine à elle, écrivez plutôt `location /`.

### 3. Vérifier

Rechargez votre serveur web, puis ouvrez `https://exemple.fr/gallery/`. Connectez-vous sur
`/gallery/admin` et publiez une photo : cela essaie d'un coup les liens, les cookies et la limite de taille.

### Mettre à jour et sauvegarder

```sh
docker compose pull && docker compose up -d
```

Avant une mise à jour, et chaque nuit, sauvegardez la base, le dossier `files` et les deux fichiers de
réglages, puis copiez-les sur une autre machine :

```sh
docker compose exec -T db pg_dump -U graphorama -Fc graphorama > database.dump
tar -cf graphorama.tar database.dump files settings.env .env
```

## Les adresses qui changent avec un sous-dossier

| Où | Adresse |
| --- | --- |
| Administration | `https://exemple.fr/gallery/admin` |
| [Ligne de commande](cli.md) (`GRAPHORAMA_URL`) | `https://exemple.fr/gallery` |
| [Webhook Stripe](sales.md) | `https://exemple.fr/gallery/webhooks/stripe` |
