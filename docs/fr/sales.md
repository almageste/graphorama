# Vendre des tirages en ligne

[English](../sales.md)

Graphorama vend des tirages (ou des objets), payés par carte avec **Stripe Checkout**. Le
visiteur choisit un format et une quantité sur la fiche photo, commande tout de suite ou
remplit un panier, paie sur la page de Stripe, et la commande apparaît dans l'administration.
Vous la transmettez ensuite au laboratoire.

La vente est facultative : sans configuration Stripe, la fiche photo affiche les formats et
leurs prix, avec un renvoi vers la page Contact.

## Ce que voit l'acheteur

1. Sur la fiche photo, il choisit un format (Admin > Produits, puis la fiche de chaque photo)
   et une quantité (1 à 10). Le bouton affiche le total.
2. « Commander » ouvre la page de paiement de Stripe, avec la vignette web filigranée, le
   format, la quantité et le prix. Stripe demande l'adresse de livraison.
3. Ou bien « Ajouter au panier » : il reste sur la fiche et continue sa visite. Le lien
   « Panier » du menu (avec le nombre de tirages) mène à la page du panier : quantités,
   retrait d'un article, total, puis « Commander » ouvre une seule page de paiement avec
   un article par tirage.
4. Après le paiement, il revient sur la page « Merci » de la galerie, et le panier se vide.

Le panier est gardé dans un cookie du navigateur pendant 30 jours, sans compte : il ne
contient que les choix du visiteur (photo, format, quantité), jamais un prix. C'est un
cookie nécessaire au service demandé, pas un traceur. Il compte 20 articles au plus, et
10 exemplaires par article. Un article qui n'est plus proposé (photo masquée, format
retiré) est retiré du panier, avec un message.

Le prix vient toujours du catalogue, jamais du formulaire : modifier la page dans le
navigateur ne change pas le montant. Un format à moins de 0,50 € (minimum d'un paiement par
carte) reste affiché, sans achat en ligne.

## Configurer Stripe

1. Créez un compte sur [stripe.com](https://stripe.com). Le **mode test** fonctionne tout de
   suite, sans activer le compte ni donner de coordonnées bancaires.
2. Dans *Développeurs > Clés API*, copiez la clé secrète de test (`sk_test_…`). Pour limiter
   les droits, créez plutôt une clé restreinte (`rk_test_…`) avec le seul droit
   « Checkout Sessions : écriture ».
3. Renseignez les variables d'environnement du serveur :

   ```
   STRIPE_SECRET_KEY=sk_test_…
   STRIPE_WEBHOOK_SECRET=whsec_…    # étape suivante
   STRIPE_SHIPPING_COUNTRIES=FR     # pays de livraison, séparés par des virgules
   ```

4. Dans *Développeurs > Webhooks*, ajoutez une destination :
   - URL : `https://<votre site>/webhooks/stripe` ;
   - événements : `checkout.session.completed` et `checkout.session.async_payment_succeeded`.

   Stripe affiche alors le secret de signature `whsec_…` : c'est `STRIPE_WEBHOOK_SECRET`.
   Pour un serveur sur votre ordinateur, `stripe listen --forward-to localhost:3000/webhooks/stripe`
   (Stripe CLI) donne un secret temporaire.

Le serveur refuse de démarrer si la configuration est incomplète, et refuse une clé réelle
(`sk_live_…`) si le site n'est pas en https. Au démarrage, le journal indique
`payment="stripe (test mode)"`.

L'acheteur paie toujours le prix affiché sur la galerie, en euros : chaque session de paiement
désactive la conversion automatique de devise de Stripe (Adaptive Pricing), même si elle est
activée dans le tableau de bord. La livraison est limitée à la France par défaut.

## La commande

Quand le paiement est encaissé, Stripe appelle le webhook. Graphorama :

- vérifie la signature (HMAC-SHA256 avec `STRIPE_WEBHOOK_SECRET`) et refuse une notification
  de plus de 5 minutes, ce qui empêche de rejouer une ancienne notification ;
- crée la commande au statut « payée », avec le montant réellement payé, l'adresse de
  livraison et l'e-mail de l'acheteur ; elle apparaît dans *Admin > Commandes* ;
- ne crée qu'une commande par paiement : Stripe peut renvoyer la même notification, la
  réponse est la même et rien n'est dupliqué.

Une commande contient un ou plusieurs articles : photo, format, quantité et prix unitaire,
avec le titre et le libellé du format au moment de l'achat. Les articles voyagent dans les
métadonnées de la session Stripe (`graphorama_item_0`, `graphorama_item_1`…), posées par le
serveur et revenues signées.

La page « Merci » reprend les articles, le total et le numéro de commande,
sans le nom ni l'adresse de l'acheteur. Si la notification n'est pas encore arrivée, elle
annonce un paiement en cours de confirmation.

Si une photo a été masquée entre-temps, la commande est enregistrée quand même. Une page de
paiement expire au bout de 31 minutes ; pendant ce temps (et 10 minutes de plus, le temps
que la notification arrive), ses photos et ses produits ne peuvent pas être supprimés : l'admin
propose de les masquer ou de les retirer de la vente, puis de les supprimer plus tard. Un
paiement encaissé trouve donc toujours sa photo et son fichier d'impression.

**Limite connue : moyens de paiement différés.** Avec un prélèvement SEPA ou un virement,
activés dans le tableau de bord de Stripe, l'argent arrive plusieurs jours après la page de
paiement (`checkout.session.async_payment_succeeded`). La protection, elle, s'arrête
41 minutes après l'ouverture du paiement. Si une photo ou un produit de ce paiement est
supprimé entre-temps, le paiement est encaissé mais la commande ne peut pas être
enregistrée : le webhook échoue, et Stripe le signale dans son tableau de bord. Tant que ces
moyens sont activés, masquez une photo plutôt que de la supprimer, ou attendez quelques
jours. Les moyens proposés aujourd'hui (carte et paiements instantanés) ne sont pas
concernés.

Une notification bien signée mais au contenu inattendu reçoit une erreur « unexpected
content », distincte d'une signature refusée, et apparaît en erreur dans le journal.

Chaque connexion (adresse IP, ou bloc /64 en IPv6) peut ouvrir 20 paiements par tranche de
10 minutes : au-delà, la fiche photo (ou le panier) demande de réessayer plus tard. Cela évite qu'un script
remplisse le tableau de bord de Stripe ou épuise sa limite d'appels.

## Les e-mails

Une fois la commande enregistrée, deux e-mails partent, dans la langue du portfolio :

- au photographe : photo, format, quantité, montant payé, acheteur et adresse de livraison,
  avec un lien vers la commande dans l'admin. « Répondre » écrit à l'acheteur. Il part à
  l'adresse de notification des réglages, sinon aux comptes du portfolio ;
- à l'acheteur : le récapitulatif de sa commande. « Répondre » écrit au photographe si une
  adresse de notification est renseignée dans les réglages ; sinon l'e-mail n'invite pas à
  répondre (l'adresse d'un compte sert à se connecter à l'admin et n'est jamais montrée).

Le nom et l'adresse saisis par l'acheteur chez Stripe sont bornés à 200 caractères chacun et
présentés comme tels dans l'e-mail du photographe. Une adresse e-mail d'acheteur en Unicode
(`élodie@…`) est refusée par l'envoi : la page de la commande le signale, il faut alors
écrire à l'acheteur depuis sa messagerie. Le journal ne montre que des adresses masquées
(`c***@exemple.fr`).

Stripe n'envoie un reçu à l'acheteur que si l'option *Paramètres > E-mails clients >
Paiements réussis* est activée (jamais en mode test). Graphorama ne le promet pas.

L'e-mail ne contient jamais de lien vers le fichier d'impression : un lien signé ne vit que
15 minutes. Le lien mène à la page de la commande ; après la connexion, l'admin y revient
directement, et le bouton « Télécharger le fichier d'impression » crée alors un lien signé
neuf. Le fichier est téléchargé, jamais ouvert dans le navigateur.

Les textes sont dans le thème, un fichier par langue (`templates/mail/order-admin.fr.txt`,
`order-customer.fr.txt`…).

Configuration : `SMTP_HOST`, `SMTP_PORT`, `SMTP_TLS`, `SMTP_USERNAME`, `SMTP_PASSWORD` et
`MAIL_FROM` (voir `.env.example`). N'importe quel serveur SMTP convient : Scaleway
Transactional Email, celui de votre hébergeur, ou une boîte de test comme Mailtrap ou Mailpit
pour les essais (les e-mails y sont retenus, personne ne les reçoit).

Un e-mail qui n'a pas pu partir n'empêche pas d'enregistrer la commande. La page de la commande
indique l'état de chaque e-mail et propose « Envoyer les e-mails manquants » ; une nouvelle
notification de Stripe rattrape aussi les e-mails manquants, sans jamais les envoyer deux fois :
chaque envoi est d'abord réservé en base, et une notification ou un clic simultanés le
trouvent réservé. Une réservation de plus de 5 minutes (serveur arrêté pendant l'envoi) peut
être reprise. Les e-mails partent juste après la réponse à Stripe, qui attend une réponse
rapide.
Sans `SMTP_HOST`, les e-mails sont seulement signalés dans le journal.

## Essayer sans compte Stripe

Un faux Stripe est fourni pour les essais et les démonstrations. Il imite l'API, affiche une
page de paiement factice et envoie la notification signée à la galerie :

```
go run ./tools/fake-stripe -webhook http://localhost:3000/webhooks/stripe
STRIPE_SECRET_KEY=sk_test_fake STRIPE_WEBHOOK_SECRET=whsec_fake \
  STRIPE_API_URL=http://localhost:12111 go run ./cmd/server
```

Le faux Stripe accepte aussi `POST /c/pay/<session>/resend`, qui renvoie la notification d'une
session payée, comme le bouton « Renvoyer » du tableau de bord de Stripe.

Pour voir les e-mails en local, lancez Mailpit (`docker run -p 1025:1025 -p 8025:8025
axllent/mailpit`) et ajoutez `SMTP_HOST=localhost SMTP_PORT=1025 SMTP_TLS=none
MAIL_FROM=galerie@exemple.fr` : les e-mails s'affichent sur http://localhost:8025.

`STRIPE_API_URL` ne sert qu'aux essais : le serveur la refuse avec une clé réelle.
