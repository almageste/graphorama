// The three parts of the documentation. The header shows them as tabs, and the menu on the left only
// lists the pages of the current one.
const pages = (...slugs) => slugs.map((slug) => ({ slug }));
const group = (label, fr, items) => ({ label, translations: { fr }, items });

export const sections = [
  { label: 'Quick start', fr: 'Démarrage rapide', slug: 'quickstart', items: pages('tour', 'quickstart', 'install') },
  {
    label: 'Guides', fr: 'Guides', slug: 'guides', items: [
      ...pages('guides'),
      group('Your gallery', 'Votre galerie', pages('admin', 'themes', 'cli', 'disks', 'sales')),
      group('Your server', 'Votre serveur', pages('maintain', 'portfolios', 'proxy')),
    ],
  },
  { label: 'Contribute', fr: 'Contribuer', slug: 'contributing', items: pages('contributing', 'architecture', 'api') },
];

export const sidebar = sections.map(({ label, fr, items }) => group(label, fr, items));
