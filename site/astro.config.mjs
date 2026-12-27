import starlight from '@astrojs/starlight';
import { defineConfig } from 'astro/config';
import { sidebar } from './src/sections.mjs';
import { repository, soon } from './src/soon.mjs';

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
      social: soon ? [] : [{ icon: 'github', label: 'GitHub', href: repository }],
      customCss: ['./src/styles/site.css'],
      components: { Header: './src/components/Header.astro', Sidebar: './src/components/Sidebar.astro' },
      routeMiddleware: './src/route.mjs',
      sidebar,
    }),
  ],
});
