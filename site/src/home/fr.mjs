// Textes français de la page d'accueil, mêmes clés que en.mjs.
export default {
  title: 'Graphorama, la galerie photo que vous hébergez vous-même',
  description: 'Un logiciel libre pour mettre vos photos en ligne sur votre propre site, choisir son apparence et vendre des tirages si vous le souhaitez.',
  heading: 'Vos photos, sur votre propre site.',
  intro: 'Graphorama est une galerie photo libre qui tourne sur votre serveur. Publiez depuis votre navigateur, choisissez son apparence et vendez des tirages si vous le souhaitez.',
  start: 'Commencer',
  code: 'Voir le code',
  shots: {
    home: "Page d'accueil d'une galerie d'exemple : une grande photo de crêtes au lever du soleil, sous le nom du photographe",
    phone: "Page d'une photo sur un téléphone : un phare au crépuscule",
    upload: "Page d'envoi de l'administration : trois photos prêtes à publier, avec leurs titres, leur série, leurs tags et les formats de tirage",
    sale: "Page d'une photo avec sa fiche technique et trois formats de tirage en vente",
  },
  doors: {
    label: 'Documentation',
    items: [
      { title: 'Démarrage rapide', text: 'Essayez Graphorama sur votre ordinateur, ou mettez votre galerie en ligne avec une seule commande.', links: [['Choisir sa voie', 'quickstart/'], ['Installer sur un serveur, pas à pas', 'install/']] },
      { title: 'Guides', text: "Publier, changer l'apparence, vendre des tirages, mettre à jour et sauvegarder : une page pour chaque tâche.", links: [['Tous les guides', 'guides/'], ['Publier et organiser ses photos', 'admin/']] },
      { title: 'Contribuer', text: "L'organisation du code, l'API HTTP et la façon de proposer une modification.", links: [['Architecture', 'architecture/'], ["Référence de l'API", 'api/'], ['Travailler sur le code', 'contributing/']] },
    ],
  },
  looks: {
    title: 'Une apparence que vous choisissez',
    text: "Partez d'un des six styles, puis changez les couleurs, les polices, le logo et les textes avec un aperçu en direct. Vos visiteurs ne voient rien avant la publication.",
    legend: "Style de la galerie d'exemple",
    names: { light: 'Galerie claire', darkroom: 'Chambre noire', 'old-paper': 'Papier ancien', workshop: 'Atelier', mist: 'Brume', notebook: 'Carnet' },
    alt: 'La même page de série dans le style',
    link: ["Les thèmes et l'apparence", 'themes/'],
  },
  publish: {
    title: 'Déposez vos photos, publiez',
    text: 'Votre navigateur prépare les tailles web, ajoute le filigrane et retire les métadonnées, position GPS comprise. Les originaux restent sur votre ordinateur.',
    points: ["Des séries et des tags, dans l'ordre de votre choix", "Des tags suggérés par IA si vous l'activez, jamais publiés sans votre accord", 'Une ligne de commande pour les exports par lots'],
    link: ['Publier et organiser ses photos', 'admin/'],
  },
  sell: {
    title: 'Vendez des tirages, si vous le souhaitez',
    text: 'Choisissez les formats et les prix. Vos visiteurs paient par carte sur votre propre compte Stripe, sans créer de compte sur votre site.',
    points: ["Vous vérifiez chaque commande avant l'envoi au laboratoire, ou vous laissez Gelato imprimer et expédier", "L'acheteur suit sa commande sur une page privée", "Les fichiers d'impression restent privés : personne ne les télécharge depuis le site"],
    link: ['Comment fonctionne la vente', 'sales/'],
  },
  own: {
    title: 'Elle reste à vous',
    items: [
      ['Sur votre serveur', 'À votre adresse, avec le HTTPS automatique et une copie de la base de données chaque nuit.'],
      ['Aucun traceur', 'Ni publicité, ni statistiques de visite, ni bandeau de cookies à fermer.'],
      ['Plusieurs sites', 'Chacun avec son domaine, son apparence et ses comptes, sur la même installation.'],
      ['Deux langues', "La galerie et son administration en français ou en anglais."],
    ],
  },
  build: {
    title: 'Un code fait pour être lu et modifié',
    text: "Un binaire Go, une base PostgreSQL. Les règles métier sont au centre et ne savent rien des services qui les entourent : chacun est un adaptateur que l'on peut remplacer, ou ne pas activer.",
    inbound: ['Entrées', ['Pages publiques', 'Administration', 'API HTTP et ligne de commande', 'Webhooks']],
    core: ['Cœur', ["Cas d'usage", 'Règles métier']],
    outbound: ['Adaptateurs', ['PostgreSQL', 'Disque ou stockage S3', 'Stripe, Gelato', 'SMTP, IA pour les tags']],
    links: [['Architecture', 'architecture/'], ["Référence de l'API", 'api/'], ['Travailler sur le code', 'contributing/']],
  },
  end: {
    title: 'Mettez la vôtre en ligne',
    text: 'Sur un serveur Debian ou Ubuntu dont le nom de domaine pointe déjà vers lui :',
    copy: 'Copier',
    copied: 'Copié',
    link: ["Le guide d'installation", 'install/'],
  },
  // Remplacent ces textes tant que le code n'est pas public (src/soon.mjs).
  soon: { start: 'Lire la documentation', title: 'Bientôt disponible', text: "À l'ouverture, une seule commande installera votre galerie sur un serveur Debian ou Ubuntu. Le guide montre déjà chaque étape." },
  footer: { license: 'Logiciel libre, licence AGPL-3.0', sample: "La galerie montrée est un exemple. Ses paysages sont dessinés par un programme.", other: ['English', '/', 'en'] },
};
