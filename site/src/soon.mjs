// COMING_SOON=1 builds the site shown before version 1.0, the first one the installer can install: a banner
// on every page and no installer. Without it, the site is complete.
export const soon = process.env.COMING_SOON === '1';
export const repository = 'https://github.com/almageste/graphorama';
export const contact = 'contact@graphorama.app';
export const banners = {
  en: `<strong>Coming soon.</strong> The code is on <a href="${repository}">GitHub</a>, and you can already try Graphorama on your computer. Installing it on a server comes with version 1.0. A question? <a href="mailto:${contact}">${contact}</a>`,
  fr: `<strong>Bientôt disponible.</strong> Le code est sur <a href="${repository}">GitHub</a>, et vous pouvez déjà essayer Graphorama sur votre ordinateur. L'installation sur un serveur arrive avec la version 1.0. Une question ? <a href="mailto:${contact}">${contact}</a>`,
};
