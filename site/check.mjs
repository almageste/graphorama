// Checks the built site: every internal link and anchor leads somewhere, each page exists in both
// languages, nothing is loaded from another site, and the search has its index. Before the code is public,
// every page has the banner and none links to the repository.
import { readdir, readFile, stat } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { repository, soon } from './src/soon.mjs';

const dist = join(dirname(fileURLToPath(import.meta.url)), 'dist');
const errors = [];
const files = (await readdir(dist, { recursive: true })).filter((f) => f.endsWith('.html'));
const pages = new Map();
for (const f of files) pages.set('/' + f.replace(/index\.html$/, ''), await readFile(join(dist, f), 'utf8'));
const unescape = (s) => s.replace(/&amp;/g, '&').replace(/&#x?[0-9a-f]+;/gi, (e) => new Map([['&#39;', "'"]]).get(e) ?? e);

for (const [url, html] of pages) {
  if (url === '/404.html') continue;
  if (url.startsWith('/fr/') ? !pages.has(url.slice(3)) : !pages.has('/fr' + url)) errors.push(`${url}: missing in the other language`);
  if (soon && !html.includes('sl-banner')) errors.push(`${url}: no banner`);
  for (const [, link] of html.matchAll(/<a\b[^>]*\shref="([^"]*)"/g)) {
    const target = new URL(unescape(link), 'https://graphorama.app' + url);
    if (soon && link.startsWith(repository)) errors.push(`${url}: links to the repository, not public yet`);
    if (target.origin !== 'https://graphorama.app') continue;
    const page = pages.get(target.pathname);
    if (!page) {
      if (!(await stat(join(dist, target.pathname)).catch(() => null))?.isFile()) errors.push(`${url}: broken link ${link}`);
    } else if (target.hash && !page.includes(`id="${decodeURIComponent(target.hash.slice(1))}"`)) errors.push(`${url}: unknown anchor ${link}`);
  }
  for (const [, link] of html.matchAll(/<(?:script|img|iframe)\b[^>]*\ssrc="([^"]*)"/g)) {
    if (/^(https?:)?\/\//.test(link)) errors.push(`${url}: loads ${link} from another site`);
    else if (link.startsWith('/') && !(await stat(join(dist, unescape(link).split('?')[0])).catch(() => null))) errors.push(`${url}: missing file ${link}`);
  }
}
for (const f of [...(soon ? [] : ['install.sh']), 'pagefind/pagefind.js', 'sitemap-index.xml']) {
  if (!(await stat(join(dist, f)).catch(() => null))) errors.push(`missing ${f}`);
}
const index = JSON.parse(await readFile(join(dist, 'pagefind/pagefind-entry.json'), 'utf8'));
for (const lang of ['en', 'fr']) if (!index.languages[lang]?.page_count) errors.push(`search: nothing indexed in “${lang}”`);
if (errors.length) {
  console.error(errors.join('\n'));
  process.exit(1);
}
console.log(`${pages.size} pages checked, search in ${Object.keys(index.languages).join(' and ')}`);
