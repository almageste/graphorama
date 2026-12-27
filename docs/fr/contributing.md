# Travailler sur le code

[English](../contributing.md)

Un bug signalé, une traduction, une phrase plus claire dans cette documentation ou un nouvel adaptateur :
tout est bienvenu.

## Avant une grosse modification

Ouvrez d'abord un [ticket](https://github.com/almageste/graphorama/issues), pour se mettre d'accord sur le
besoin. Le [cahier des charges](../../SPEC.md) (en anglais) dit ce que fait Graphorama et ce qu'il laisse
volontairement de côté : la vente de fichiers numériques, les galeries privées, le pistage des visiteurs.

## Le lancer depuis les sources

Il faut la dernière version stable de [Go](https://go.dev/dl/), et Docker pour la base de données.

```sh
git clone https://github.com/almageste/graphorama
cd graphorama
cp .env.example .env               # renseignez FILE_SIGNING_SECRET (openssl rand -hex 32)
docker compose up -d db            # PostgreSQL local
go run ./cmd/server                # http://localhost:3000
```

Pour avoir 20 photos d'exemple, mettez `DEMO_CONTENT=true` dans `.env` avant le premier démarrage. Pour un
compte de l'administration :

```sh
go run ./cmd/server user create vous@example.com
```

Pour voir un changement de gabarit ou de feuille de style sans redémarrer, mettez
`THEME_DIR=themes/default`. Pour essayer la vente sans compte Stripe, lancez le
[faux Stripe](sales.md#essayer-sans-compte-stripe).

## Vérifier votre modification

```sh
go test -short ./...               # tests rapides, sans Docker
go test ./...                      # tous, avec un vrai PostgreSQL et un vrai serveur S3
gofmt -l . && go vet ./...         # format et analyse
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./...
```

Les mêmes contrôles tournent sur chaque pull request.

## Ce qu'une modification doit respecter

- **Les couches.** Voir [Architecture](architecture.md). Un test échoue si un import va dans le mauvais
  sens.
- **Un site n'en voit jamais un autre.** Une nouvelle table porte `portfolio_id`, et chaque requête filtre
  dessus.
- **Les photos restent protégées.** Pas d'adresse publique pour un fichier d'impression, pas de métadonnées
  dans un fichier web.
- **Rien ne devient obligatoire.** Le serveur doit toujours démarrer avec une base et un disque seulement.
- **La base avance.** Ajoutez un fichier numéroté dans `internal/adapters/postgres/migrations/` ; ne
  modifiez jamais un fichier déjà fusionné.
- **Peu de dépendances.** La bibliothèque standard d'abord ; expliquez toute nouvelle dépendance dans la
  pull request.
- **Deux langues.** Le code, ses commentaires et les commits sont en anglais. Un texte de l'interface
  s'écrit en anglais dans le gabarit, et sa traduction française va dans `themes/default/locales/fr.json`.
  Une page de `docs/` a sa traduction dans `docs/fr/`.

## La proposer

Un sujet par pull request, avec un test qui échoue sans la modification. Les messages de commit sont en
anglais et commencent par un verbe ; citez l'exigence du cahier des charges s'il y en a une :
`F-22: add the watermark to the CLI`.

En contribuant, vous publiez votre travail sous la licence du projet,
[AGPL-3.0 ou ultérieure](../../LICENSE).

## Modifier ce site

Les pages sont les fichiers Markdown de `docs/`. Pour les prévisualiser, avec Node.js :

```sh
cd site
npm ci
npm run dev                        # http://localhost:4321
npm run build                      # vérifie aussi les liens et les deux langues
```
