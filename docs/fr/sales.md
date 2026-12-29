# Vendre des tirages en ligne

[English](../sales.md)

Graphorama vend des tirages, des objets et des livres photo, payés par carte avec **Stripe Checkout**. Le
visiteur choisit un format et une quantité sur la fiche photo, commande tout de suite ou
remplit un panier, paie sur la page de Stripe, et la commande apparaît dans l'administration.
Vous la transmettez ensuite au laboratoire.

La vente est facultative : sans compte Stripe, la fiche photo affiche les formats et
leurs prix, avec un renvoi vers la page Contact.

## Avant de vendre

:::caution[Attention]
Vendre ou expédier certains produits peut s'accompagner d'obligations légales. Elles dépendent de votre
pays, de votre statut et de ce que vous vendez. Par exemple :

- **les éditions limitées** : des règles peuvent s'appliquer aux œuvres d'art, ou aux ventes sous le statut
  d'artiste-auteur ;
- **les livres** : un ouvrage vendu au public peut devoir être déclaré ou déposé (dépôt légal).

Ce ne sont que des exemples, et Graphorama ne vérifie rien de tout cela à votre place. **Ceci n'est pas un
conseil juridique** : faites vos propres recherches, ou consultez un expert du domaine.
:::

## Ce que voit l'acheteur

1. Sur la fiche photo, il choisit un format (Admin > Produits, puis la fiche de chaque photo)
   et une quantité (1 à 10). Le bouton affiche le total.
2. Si le panier est vide, « Commander » ouvre la page de paiement de Stripe, avec la vignette web filigranée, le
   format, la quantité et le prix. Stripe demande l'adresse de livraison.
3. Ou bien « Ajouter au panier » : il reste sur la fiche et continue sa visite. Le lien
   « Panier » du menu (avec le nombre d'articles) mène à la page du panier : quantités,
   retrait d'un article, total, puis « Commander » ouvre une seule page de paiement avec
   une ligne par article. Sur téléphone, une icône de panier à côté du menu affiche ce
   nombre dans une pastille rouge.
   Si le panier contient déjà des articles, « Commander » sur la page d'une photo ou d'un
   livre y ajoute l'article et mène à la page du panier : l'acheteur vérifie la commande
   complète, puis paie une seule fois.
4. Après le paiement, il revient sur la page « Merci » de la galerie, et le panier se vide.

Le panier est gardé dans un cookie du navigateur pendant 30 jours, sans compte : il ne
contient que les choix du visiteur (photo ou livre, format, quantité), jamais un prix. C'est un
cookie nécessaire au service demandé, pas un traceur. Il compte 20 articles au plus, et
10 exemplaires par article. Un article qui n'est plus proposé (photo ou livre masqué,
format retiré) est retiré du panier, avec un message.

Le prix vient toujours du catalogue, jamais du formulaire : modifier la page dans le
navigateur ne change pas le montant. Un format à moins de 0,50 € (minimum d'un paiement par
carte) reste affiché, sans achat en ligne.

## Livres photo

Un [livre photo](admin.md#livres-photo) s'achète depuis sa page, dans le même panier que les tirages : une
seule page de paiement, une seule commande. La page de la commande mène au livre et télécharge son PDF,
par un lien privé valable 15 minutes. Des règles légales peuvent s'appliquer : voir
[Avant de vendre](#avant-de-vendre).

- **À la main** : vous imprimez le livre ou le prenez dans votre stock, puis vous marquez la commande
  comme expédiée.
- **Avec [Gelato](#imprimer-automatiquement-avec-gelato)** : sur la page du livre, réglez *Impression* sur
  *Gelato* et saisissez l'UID du produit comme référence du labo. La commande y part alors comme un tirage,
  avec le PDF et son nombre de pages.

Gelato veut un seul PDF : la couverture entière sur une page large (dos, tranche, face avant), une page
blanche, les pages intérieures une par une, puis une page blanche. Un livre de 30 pages intérieures donne
donc un PDF de 33 pages. Graphorama compte les pages mais ne vérifie pas leurs dimensions : ouvrez chez
Gelato le brouillon de la première commande avant de l'imprimer.

Vous choisissez la reliure de chaque livre, souple ou rigide, avec sa référence du labo ; les visiteurs ne
choisissent pas. Gelato décide du lieu d'impression. En décembre 2026, ses livres souples destinés à la
France y étaient imprimés, et ses livres rigides en Allemagne.

Les livres suivent les mêmes règles que les tirages pour les [frais de port](#frais-de-port).

Un livre commandé ne se supprime pas : masquez-le, ou retirez-le de la vente.

## Frais de port

Par défaut, rien ne s'ajoute au prix des produits : incluez le port dans vos prix, ou réglez les frais
de port dans *Admin > Frais de port*. Graphorama n'impose aucun montant.

1. Créez un **groupe**, avec le nom que vous voulez. Un groupe par imprimeur est un bon début, puisque
   chacun envoie son propre colis ; « Tirages signés » peut en être un autre, plus cher si les tirages
   passent par chez vous.
2. Donnez-lui un tarif pour le **premier exemplaire**, et un pour **chaque exemplaire en plus**.
3. Sur la page de chaque produit, dans *Produits*, et de chaque livre, dans *Livres*, choisissez son groupe.

Dans un panier, les produits d'un même groupe partagent leur port, et les frais des différents groupes
s'additionnent. Avec 5 € puis 1 € pour « Labo », et 15 € puis 5 € pour « Tirages signés », deux tirages
du labo et un tirage signé coûtent 6 € + 15 € = 21 € de port.

- **Un tarif propre à un produit** : un grand format, par exemple, peut remplacer le tarif de son groupe
  par le sien. Dans le colis d'un groupe, le tarif « premier exemplaire » le plus élevé est payé une fois,
  et tous les autres exemplaires paient leur tarif « en plus ». Un produit avec son propre tarif et sans
  groupe voyage seul.
- **Un autre tarif à partir d'un montant** : un groupe peut coûter un autre prix, ou rien, dès que le
  panier contient assez de ses produits. Seuls les produits du groupe comptent. Exemple : 3 €, puis
  0,01 € à partir de 35 €.
- Un produit sans groupe ni tarif est expédié sans frais. La page *Frais de port* liste ceux en vente.
- L'acheteur voit le port d'un exemplaire sur la fiche photo ou la page du livre, puis le montant exact
  dans le panier, sur la page de paiement et dans les e-mails. Le nom des groupes n'est affiché qu'à vous.
- Un format vendu en édition limitée est un produit à part : mettez-le dans le groupe des tirages signés.
- Les tarifs sont les mêmes pour tous les pays de livraison.
- Un changement s'applique tout de suite. Une commande garde le montant payé.

Certains produits ont des règles légales sur le port, selon le pays : à vous de choisir des tarifs qui les
respectent.

## Éditions limitées

Un format vendu en édition limitée est un produit à part dans le catalogue, du type **Tirage d'art
numéroté**. Les autres produits restent libres, sans limite. Des règles légales peuvent s'appliquer : voir
[Avant de vendre](#avant-de-vendre).

1. Dans *Produits*, ajoutez par exemple « 20 × 30 cm, numéroté », du type *Tirage d'art numéroté*.
2. Sur la page d'une photo, cochez-le dans les produits proposés et enregistrez. Le site ne l'affiche
   pas encore.
3. Dans *Éditions limitées*, sur la même page, fixez son nombre d'exemplaires, par exemple 30. Il est
   maintenant en vente.

Le nombre d'exemplaires et le registre appartiennent à la photo : le même format peut avoir
30 exemplaires sur une photo, 5 sur une autre, et ne pas être proposé sur une troisième. Une photo peut
avoir plusieurs éditions, par exemple 30 en 20 × 30 cm et 2 en 40 × 60 cm. Tant qu'une photo a une édition
dans un format, son produit reste un tirage d'art numéroté.

- La page publique affiche le nombre d'exemplaires, s'ils sont signés, et combien il en reste. Les
  navigateurs la gardent une minute : le paiement vérifie de nouveau.
- Une commande contient au plus un exemplaire d'une édition, et un panier avec un tirage limité se
  paie seulement par carte. L'ouverture de la page de paiement réserve l'exemplaire pendant
  41 minutes. Le numéro, le plus petit encore libre, est donné à la confirmation du paiement : il
  figure sur la page « Merci », sur la page de suivi, dans les e-mails et sur la page de la commande.
- Le temps de la réservation, un cookie reconnaît le navigateur qui a ouvert la page de paiement :
  un acheteur qui revient et recommence n'est pas bloqué par sa propre réservation. Il est nécessaire
  à l'achat et ne contient qu'un nombre aléatoire.
- Dans de rares cas, un paiement est confirmé longtemps après l'expiration de sa page, alors que
  quelqu'un d'autre a acheté le dernier exemplaire. Un acheteur peut aussi payer deux fois, depuis deux
  pages qu'il a ouvertes. La commande est alors enregistrée sans numéro :
  l'administration et votre e-mail vous demandent de rembourser cet article, depuis votre compte
  Stripe.
- **Le registre**, sur la page de l'édition, liste chaque tirage : numéro, propriétaire, date,
  signature et état. Les ventes du site s'ajoutent toutes seules. Ajoutez à la main les tirages vendus
  ailleurs, offerts ou gardés, et ceux réalisés avant l'édition : leurs numéros ne sont plus en vente.
  Les épreuves d'artiste sont numérotées à part (EA 1, EA 2…). Le registre se télécharge en CSV.
- Chaque tirage a un **certificat d'authenticité** à imprimer depuis le registre : photo, auteur,
  format, numéro et date de la signature. Il ne nomme pas l'acheteur, et reprend le nombre
  d'exemplaires annoncé à la vente, même si vous l'avez baissé depuis. Appuyez sur *Imprimer le
  certificat*, puis signez-le à la main.
- Annuler une commande qui n'est pas partie au labo rend son numéro. Une fois au labo, le tirage
  existe peut-être : libérez ou retirez le numéro vous-même dans le registre. Un tirage abîmé peut être
  remplacé par un nouveau avec le même numéro. Aucune ligne n'est jamais effacée.
- Un achat en mode test de Stripe ne prend pas de vrai numéro : le registre l'affiche *Test 1*, *Test 2*…,
  à côté des vrais tirages 1, 2…
- Avec l'[impression automatique](#imprimer-automatiquement-avec-gelato), Gelato envoie un tirage limité
  à l'**auteur de la photo**, à l'adresse indiquée dans *Artistes*. Il le numérote, le signe et
  l'expédie à l'acheteur, puis vous marquez la commande comme expédiée. Si l'auteur n'a pas d'adresse,
  rien n'est envoyé et la page de la commande le dit. Un panier qui contient aussi des tirages libres
  donne deux commandes chez Gelato : les tirages libres vont directement à l'acheteur. L'auteur est celui
  de la photo au moment de la vente. La page de suivi de l'acheteur ne montre jamais le colis envoyé à
  l'auteur.
- Le nombre d'exemplaires peut changer jusqu'au premier tirage numéroté. Ensuite, il ne peut que
  baisser, et des tirages annoncés comme signés le restent : ce sont des promesses aux acheteurs.
- Dès qu'un tirage est numéroté, ou en cours d'achat, le produit garde son nom et son type dans
  le catalogue. Son prix et son laboratoire peuvent encore changer : une nouvelle référence doit
  correspondre au même format.
- Terminer une édition arrête sa vente pour de bon. Une édition ne se supprime que tant qu'aucun tirage
  n'est numéroté.
- Au-delà de 30 exemplaires d'une photo, l'administration affiche un rappel sur les règles fiscales
  françaises des œuvres d'art, sans rien bloquer. Ce n'est pas un conseil juridique : voir
  [Avant de vendre](#avant-de-vendre).

## Connecter votre compte Stripe

Chaque site est payé sur son propre compte Stripe, connecté dans son administration.

1. Créez un compte sur [stripe.com](https://stripe.com). Le **mode test** fonctionne tout de
   suite, sans activer le compte ni donner de coordonnées bancaires.
2. Dans Stripe, ouvrez *Développeurs > Clés API* et créez une **clé restreinte**. Autorisez
   l'*écriture* pour **Checkout Sessions** et pour **Webhook Endpoints**, et rien d'autre.
3. Dans l'administration, ouvrez *Paiement*, collez la clé et tapez votre mot de passe.

C'est tout : Graphorama vérifie la clé et crée le webhook, l'adresse que Stripe appelle une fois le
paiement encaissé. Le bouton Commander apparaît sur les photos qui ont un format en vente.
Commencez avec une clé de test (`rk_test_…`) et payez avec la carte `4242 4242 4242 4242` ;
saisissez ensuite une clé réelle (`rk_live_…`) pour vendre pour de vrai. Une clé réelle n'est
acceptée que si le site est en https.

La clé est chiffrée avec `SECRETS_KEY`, un réglage du serveur que
[l'installation en une commande](install.md) contient déjà, et elle n'est plus jamais affichée : la
page n'en donne que les quatre derniers caractères. Sans `SECRETS_KEY`, aucun compte ne peut être
connecté.

- **Renouveler la clé** : saisissez la nouvelle dans la même page. Si elle appartient au même
  compte Stripe, le webhook ne change pas.
- **Changer de compte, ou le déconnecter** : la clé précédente est effacée. Un paiement déjà ouvert
  donne encore sa commande, pendant une semaine. Ensuite, vous pouvez supprimer le webhook nommé
  « Graphorama » dans *Développeurs > Webhooks* du compte précédent.

La livraison est limitée à la France par défaut : `STRIPE_SHIPPING_COUNTRIES=FR,BE,CH` la change,
pour tous les sites du serveur.

### Ou bien sur le serveur

La personne qui gère le serveur peut aussi régler un compte avec des variables d'environnement. Il
ne sert que le **premier site** du serveur, tant que ce site n'a pas son propre compte.

```
STRIPE_SECRET_KEY=rk_test_…
STRIPE_WEBHOOK_SECRET=whsec_…
```

Créez le webhook à la main dans *Développeurs > Webhooks*, avec l'URL
`https://<votre site>/webhooks/stripe` et les événements `checkout.session.completed` et
`checkout.session.async_payment_succeeded` : Stripe affiche alors son secret `whsec_…`. Pour un
serveur sur votre ordinateur, `stripe listen --forward-to localhost:3000/webhooks/stripe`
(Stripe CLI) en donne un temporaire.

Le serveur refuse de démarrer si cette configuration est incomplète, et refuse une clé réelle si le
site n'est pas en https. Au démarrage, le journal indique `payment="stripe (test mode)"`.

### Le prix payé

L'acheteur paie toujours le prix affiché sur la galerie, en euros : chaque session de paiement
désactive la conversion automatique de devise de Stripe (Adaptive Pricing), même si elle est
activée dans le tableau de bord.

## La commande

Quand le paiement est encaissé, Stripe appelle le webhook. Graphorama :

- vérifie la signature (HMAC-SHA256 avec le secret du webhook) et refuse une notification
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

## La page de l'acheteur

Chaque commande a sa propre page, dont le lien est dans l'e-mail de confirmation et sur la page
« Merci ». Elle montre l'avancement (payée, au laboratoire, expédiée, livrée), les articles, et le numéro
de suivi quand la commande est imprimée [avec Gelato](#imprimer-automatiquement-avec-gelato). Pour une
commande imprimée à la main, elle suit l'état que vous choisissez dans l'administration.

Toute personne qui a le lien peut lire la page. Elle ne montre donc ni nom, ni adresse, ni montant, ni
fichier, et les moteurs de recherche ne l'indexent pas. Le lien ne peut pas être deviné. La page d'une
commande dans l'administration y mène aussi, pour pouvoir le renvoyer.

## Imprimer automatiquement avec Gelato

[Gelato](https://www.gelato.com) imprime et expédie une commande à votre place, près de l'acheteur.
C'est facultatif : sans lui, vous transmettez vous-même chaque commande à votre laboratoire.

1. Dans votre compte Gelato, ajoutez un moyen de paiement, puis créez une clé d'API dans la partie
   *Developer*.
2. Dans l'administration, ouvrez *Impression*, collez la clé et tapez votre mot de passe. Comme la clé
   Stripe, elle est chiffrée avec `SECRETS_KEY` et n'est plus jamais affichée.
3. Dans *Produits*, réglez l'impression d'un produit sur *Gelato* et saisissez sa référence du labo :
   l'UID du produit dans le catalogue de Gelato. Graphorama vérifie que Gelato la connaît.

Vous choisissez ce qui se passe quand une commande est payée :

- **brouillon** (au début) : la commande attend chez Gelato. Rien n'est imprimé ni facturé avant votre
  clic sur « Imprimer la commande », sur sa page dans l'administration ;
- **imprimer dès qu'une commande est payée** : il n'y a plus rien à faire. L'e-mail au photographe ne
  part alors que si une adresse de notification est réglée.

Une commande payée dans le mode test de Stripe reste toujours un brouillon, quel que soit ce réglage : une
carte de test ne coûte rien au visiteur, alors que Gelato vous facturerait un vrai tirage.

Gelato vous facture chaque tirage ; l'acheteur vous paie le prix de votre catalogue. Attention à
l'écart entre les deux : il n'est pas vérifié.

Gelato reçoit le nom, l'adresse et l'e-mail de l'acheteur, et un lien privé vers le fichier
d'impression, valable 15 minutes. L'acheteur ne reçoit jamais ce fichier.

Si une commande ne peut pas partir, vous recevez un e-mail et sa page dit pourquoi : pas de fichier
d'impression, référence du labo inconnue, clé refusée, ou adresse trop longue pour les étiquettes de
Gelato (25 caractères pour le prénom et pour le nom, 35 par ligne, 30 pour la ville). Rien n'est coupé :
corrigez-la sur place et cliquez sur « Réessayer ». Une commande dont la réponse s'est perdue est
d'abord recherchée chez Gelato, pour ne jamais être imprimée deux fois.

Une commande annulée dans l'administration est aussi annulée chez Gelato, tant qu'elle n'est pas
imprimée. Quand certains articles ne sont pas imprimés par Gelato, la commande reste parmi celles à
traiter : imprimez d'abord le brouillon, puis transmettez les autres à votre laboratoire et marquez la
commande comme transmise.

Si vous connectez un autre compte Gelato, les commandes déjà parties restent dans le précédent : suivez-les
et annulez-les là-bas. Graphorama vous prévient quand une commande annulée ici peut encore être imprimée.

### Suivre les commandes

Pour que les états et le numéro de suivi reviennent tout seuls, dites à Gelato où les signaler. Dans la
partie *Developer* de votre compte Gelato, créez un webhook avec ce que donne la page *Impression* :

- son adresse, `https://<votre site>/webhooks/gelato/<identifiant>`, avec la méthode HTTP POST ;
- les événements *order status updated* et *order item tracking code updated* ;
- le type d'autorisation HMAC-SHA256, avec l'en-tête `X-Gelato-Signature` et le secret affiché après
  votre mot de passe.

La commande passe alors seule à « transmise au labo » puis « expédiée », et sa page montre le colis.
Vous recevez un e-mail quand Gelato a besoin de vous : commande en attente, en échec, annulée ou
retournée. Sans webhook, le bouton « Lire l'état chez Gelato », sur la page d'une commande, fait la même
chose à la demande.

Si vous déconnectez Gelato puis le reconnectez, le secret change : recopiez le nouveau dans le webhook.

Une commande en échec ou annulée chez Gelato n'est pas renvoyée par Graphorama : faites-la réimprimer
là-bas ou à la main. Un remboursement se fait dans Stripe.

Le fichier d'impression doit avoir les proportions du produit : Graphorama ne le vérifie pas.

## Les e-mails

Une fois la commande enregistrée, deux e-mails partent, dans la langue du portfolio :

- au photographe : photo, format, quantité, montant payé, acheteur et adresse de livraison,
  avec un lien vers la commande dans l'admin. « Répondre » écrit à l'acheteur. Il part à
  l'adresse de notification des réglages, sinon aux comptes du portfolio ;
- à l'acheteur : le récapitulatif de sa commande, avec le lien pour la suivre. « Répondre » écrit au photographe si une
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
`MAIL_FROM` (voir `.env.example`). N'importe quel serveur SMTP convient : celui de votre hébergeur, ou une boîte de test comme Mailtrap ou Mailpit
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
session payée, comme le bouton « Renvoyer » du tableau de bord de Stripe. Ses paiements sont des paiements
de test ; l'option `-live` les présente comme réels, pour essayer l'impression sans confirmation.

Ses clés de test `sk_test_alpha` et `sk_test_beta` appartiennent à deux autres comptes : connectez-les
dans la page *Paiement* de deux sites (avec `SECRETS_KEY` réglée) pour essayer des comptes séparés.
La page de paiement nomme le compte payé.

Pour essayer l'impression automatique, lancez le faux Gelato (`go run ./tools/fake-gelato`), réglez
`GELATO_API_URL=http://localhost:12112` sur le serveur et connectez la clé `fake-gelato-key` dans
*Impression*. Les commandes s'affichent sur http://localhost:12112, où vous pouvez aussi copier le webhook et les
faire avancer.

Pour voir les e-mails en local, lancez Mailpit (`docker run -p 1025:1025 -p 8025:8025
axllent/mailpit`) et ajoutez `SMTP_HOST=localhost SMTP_PORT=1025 SMTP_TLS=none
MAIL_FROM=galerie@exemple.fr` : les e-mails s'affichent sur http://localhost:8025.

`STRIPE_API_URL` ne sert qu'aux essais : le serveur la refuse avec une clé réelle.
