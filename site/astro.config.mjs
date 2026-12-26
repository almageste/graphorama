import starlight from '@astrojs/starlight';
import { defineConfig } from 'astro/config';

const group = (label, fr, slugs) => ({ label, translations: { fr }, items: slugs.map((slug) => ({ slug })) });

export default defineConfig({
  site: 'https://graphorama.app',
  trailingSlash: 'always',
  integrations: [
    starlight({
      title: 'Graphorama',
      logo: { light: '../brand/graphorama-logo.svg', dark: '../brand/graphorama-logo-inverted.svg', replacesTitle: true },
      favicon: '/favicon.svg',
      defaultLocale: 'root',
      locales: { root: { label: 'English', lang: 'en' }, fr: { label: 'Français', lang: 'fr' } },
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/almageste/graphorama' }],
      customCss: ['./src/styles/site.css'],
      sidebar: [
        group('Get started', 'Commencer', ['install', 'maintain']),
        group('Run the gallery', 'Tenir la galerie', ['admin', 'cli', 'sales', 'themes']),
        group('Go further', 'Aller plus loin', ['portfolios', 'proxy']),
      ],
    }),
  ],
});
