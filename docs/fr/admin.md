# Administration web

[English](../admin.md)

L'administration est à l'adresse `/admin` du site. Elle demande une adresse e-mail, un mot de
passe, puis le code à 6 chiffres d'une application d'authentification (Aegis, FreeOTP,
Google Authenticator, 1Password…).

## Créer un compte

Les comptes se créent depuis la machine qui a accès à la base (variable `DATABASE_URL`) :

```sh
graphorama-server user create lou@exemple.fr
```

La commande affiche **une seule fois** :

- un mot de passe tiré au sort (24 caractères), à changer dans « Mon compte » après la première connexion ;
- le secret TOTP, à saisir dans l'application d'authentification (« saisir une clé ») ;
- un lien `otpauth://`, que la plupart des applications savent ouvrir directement.

Options : `-portfolio <slug>` pour un autre portfolio que le premier, `-role instance_admin`,
`-password-stdin` pour choisir le mot de passe (12 caractères au moins) au lieu d'en tirer un.
Si l'adresse a déjà un compte, elle est simplement ajoutée au portfolio.

## Téléphone perdu, mot de passe oublié

```sh
graphorama-server user reset lou@exemple.fr
```

tire un nouveau mot de passe et un nouveau secret TOTP, et ferme toutes les sessions du compte.
`user list` liste les comptes d'un portfolio, `user delete <e-mail>` en supprime un.

## Réglages, apparence et jetons

- **Réglages** : nom du site, accroche, langue, noms de domaine (le premier est l'adresse principale ;
  celui par lequel vous êtes connecté ne peut pas être retiré), pages À propos et Contact en
  Markdown, filigrane des prochaines photos publiées, adresse pour les avis de commande.
- **Apparence** : mise en page des galeries et de la fiche photo, couleurs et polices réglables
  du thème, CSS personnalisé assaini, thème parmi ceux installés. Voir [themes.md](themes.md).
- **Jetons** : un jeton par ordinateur qui publie avec la commande `graphorama`, avec une durée
  de validité. Le jeton n'est affiché qu'une fois ; la liste montre sa dernière utilisation.

### Langue

*Réglages > Langue* choisit le français ou l'anglais pour la galerie, l'administration et les
e-mails du portfolio. Sans choix, c'est le français. Vos propres textes (titres, légendes, pages)
ne sont pas traduits. Un visiteur peut garder l'ancienne langue pendant une minute au plus, le
temps qu'une page reste dans le cache du navigateur.

## Sécurité

- Mots de passe hachés en Argon2id (19 Mio, 2 passes), jamais stockés en clair.
- Code TOTP obligatoire ; un code ne sert qu'une fois.
- Après 5 échecs en 15 minutes pour une adresse, ou 20 depuis une même machine, la connexion
  est refusée pendant 15 minutes, même avec le bon mot de passe. Derrière un proxy (Caddy, nginx), mettre `BEHIND_PROXY=true` pour compter par visiteur.
- Session de 12 heures au plus, fermée après 2 heures d'inactivité, liée au portfolio de
  l'adresse du site. Cookie `HttpOnly`, `Secure`, `SameSite=Lax` (préfixe `__Host-` en https).
- Chaque formulaire porte un jeton propre à la session, et toute requête venue d'un autre site
  est refusée (en-têtes `Sec-Fetch-Site` et `Origin`).
- Changer de mot de passe ferme les autres sessions du compte.

Le secret TOTP est stocké en clair dans la base (il faut le relire pour vérifier un code) :
protégez les sauvegardes de la base comme les mots de passe.
