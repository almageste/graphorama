// Keeps, in the menu and in the previous/next links, the section of the current page only. Adds the
// banner of the site shown before the code is public.
import { defineRouteMiddleware } from '@astrojs/starlight/route-data';
import { banners, soon } from './soon.mjs';

const holds = (entry) => (entry.type === 'group' ? entry.entries.some(holds) : entry.isCurrent);
const links = (entry) => (entry.type === 'group' ? entry.entries.flatMap(links) : [entry]);

export const onRequest = defineRouteMiddleware((context) => {
  const route = context.locals.starlightRoute;
  if (soon) route.entry.data.banner = { content: banners[route.lang] };
  const section = route.sidebar.find(holds);
  if (!section) return;
  route.sidebar = section.entries;
  const list = links(section), at = list.findIndex((link) => link.isCurrent);
  route.pagination = { prev: list[at - 1], next: list[at + 1] };
});
