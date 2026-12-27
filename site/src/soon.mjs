// COMING_SOON=1 builds the site shown before the code is public: a banner on every page, no link to the
// repository and no installer. Without it, the site is complete.
export const soon = process.env.COMING_SOON === '1';
export const repository = 'https://github.com/almageste/graphorama';
export const contact = 'contact@graphorama.app';
export const banners = {
  en: `<strong>Coming soon.</strong> The code and the installation are not open yet: you can read everything, but the commands do not work for now. A question? <a href="mailto:${contact}">${contact}</a>`,
  fr: `<strong>Bientôt disponible.</strong> Le code et l'installation ne sont pas encore ouverts : vous pouvez tout lire, mais les commandes ne fonctionnent pas pour l'instant. Une question ? <a href="mailto:${contact}">${contact}</a>`,
};
