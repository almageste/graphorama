// Prepares the pages of the site from docs/, the only source of the documentation (F-58): the title
// of each page becomes its front matter, links between pages follow the addresses of the site, and
// links to the code go to the repository. index.md is the table of contents on GitHub: the home page of
// the site is src/components/Home.astro. Also copies the installer, served at /install.sh.
import { cp, mkdir, readdir, readFile, rm, writeFile } from 'node:fs/promises';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';
import { repository, soon } from './src/soon.mjs';

const site = dirname(fileURLToPath(import.meta.url));
const root = dirname(site);
const docs = join(root, 'docs'), out = join(site, 'src/content/docs');

const slug = (name) => (name === 'index.md' ? '' : name.replace(/\.md$/, '') + '/');

/** Address on the site of a relative link found in a page of folder `from`. */
function address(link, from) {
  if (/^([a-z]+:|#|\/)/.test(link)) return link;
  const [path, anchor] = link.split('#');
  const target = join(from, path);
  const page = relative(docs, target);
  const name = page.replace(/^fr\//, '');
  if (page.startsWith('images/') || page.startsWith('fr/images/')) return '/' + page;
  if (page.endsWith('.md') && !page.startsWith('..') && !name.includes('/')) {
    return (page.startsWith('fr/') ? '/fr/' : '/') + slug(name) + (anchor ? '#' + anchor : '');
  }
  return repository + '/blob/main/' + relative(root, target) + (anchor ? '#' + anchor : '');
}

const drawings = new Map();
for (const folder of ['images', 'fr/images']) {
  for (const name of (await readdir(join(docs, folder))).filter((n) => n.endsWith('.svg'))) {
    drawings.set(`${folder}/${name}`, await readFile(join(docs, folder, name), 'utf8'));
  }
}

function convert(text, from, file) {
  text = text.replace(/\]\(([^)\s]+)\)/g, (_, link) => `](${address(link, from)})`);
  if (text.startsWith('---\n')) return text;
  // A drawing goes inside the page, without its own colors, to follow the theme chosen by the visitor.
  text = text.replace(/!\[[^\]]*\]\(\/((?:fr\/)?images\/[^)]+\.svg)\)/g, (_, path) => drawings.get(path).replace(/<style>.*<\/style>\n/, '').trim());
  // A picture that links to a video becomes a player. GitHub keeps the picture and its link.
  text = text.replace(/\[!\[([^\]]*)\]\((\/[^)]+\.webp)\)\]\((\/[^)]+\.mp4)\)/g, (_, alt, poster, video) =>
    `<video controls playsinline preload="none" width="1920" height="1080" poster="${poster}" src="${video}" aria-label="${alt.replace(/"/g, '&quot;')}"></video>`);
  const heading = text.match(/^# (.+)\n+(?:\[[^\]]+\]\([^)]+\)\n+)?/);
  if (!heading) throw new Error(`${file}: a page starts with its title`);
  const body = text.slice(heading[0].length);
  const plain = (s) => s.replace(/`/g, '').replace(/\*\*/g, '').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/\s+/g, ' ').trim();
  const description = plain(body.split(/\n\s*\n/)[0]).match(/^.{0,180}(?=\s|$)/)[0];
  return `---\ntitle: ${JSON.stringify(plain(heading[1]))}\ndescription: ${JSON.stringify(description)}\n---\n\n${body}`;
}

await rm(out, { recursive: true, force: true });
for (const folder of ['', 'fr']) {
  const from = join(docs, folder);
  await mkdir(join(out, folder), { recursive: true });
  for (const name of (await readdir(from)).filter((n) => n.endsWith('.md') && n !== 'index.md')) {
    await writeFile(join(out, folder, name), convert(await readFile(join(from, name), 'utf8'), from, join(folder, name)));
  }
}
const open = join(site, 'public');
await rm(open, { recursive: true, force: true });
await mkdir(open);
await cp(join(docs, 'images'), join(open, 'images'), { recursive: true });
await cp(join(docs, 'fr/images'), join(open, 'fr/images'), { recursive: true });
if (!soon) await cp(join(root, 'tools/install/install.sh'), join(open, 'install.sh'));
await cp(join(root, 'brand/favicon.svg'), join(open, 'favicon.svg'));
