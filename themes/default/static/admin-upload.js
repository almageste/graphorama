// Upload of photos from the administration (F-39). Everything happens in this browser: three
// reduced sizes, watermark, removal of metadata, and a print file if the photo is for sale. The
// files then go straight to the storage through signed addresses; the server processes no image.
import { readMetadata, stripJPEG, isPlainJPEG } from './photo-file.js';
import { TooLarge, open, draw, reduce, encode, loadFont, webSizes, WEB_QUALITY, CLEAN_QUALITY } from './images.js';
import { exchanges, send } from './exchanges.js';

const root = document.getElementById('upload');
const config = JSON.parse(root.dataset.config);
const text = root.dataset; // translated messages
const form = document.getElementById('upload-form');
const picker = document.getElementById('upload-files');
const drop = document.getElementById('upload-drop');
const list = document.getElementById('upload-list');
const card = document.getElementById('upload-card');
const summary = document.getElementById('upload-summary');
const button = document.getElementById('upload-publish');
const count = button.querySelector('span');
const rowTemplate = document.getElementById('upload-row');

const PRINT_QUALITY = 0.92;
const { call } = exchanges(root, form);
const items = [];
let working = false;
let suggesting = 0, suggestions = Promise.resolve(), silent = 0; // tags suggested by AI, after each photo

// ---- Choice of the files ----------------------------------------------------------------------

function refresh() {
  const waiting = items.filter((i) => i.state === 'ready' || i.state === 'failed').length;
  const sent = items.filter((i) => i.state === 'done');
  card.hidden = items.length === 0;
  summary.textContent = (sent.some((i) => i.hidden) ? text.uploaded : text.summary).replace('%1', sent.length).replace('%2', items.length);
  button.disabled = working || waiting === 0;
  count.textContent = waiting ? ` (${waiting})` : '';
}

function setStatus(item, state, message) {
  item.state = state;
  item.row.dataset.state = state;
  item.status.textContent = message;
}

function setStep(item, name) {
  let before = true;
  for (const el of item.steps) {
    if (el.hidden) continue;
    if (el.dataset.step === name) { before = false; el.dataset.on = 'run'; } else el.dataset.on = before ? 'done' : '';
  }
}

async function add(files) {
  for (const file of files) {
    const row = rowTemplate.content.firstElementChild.cloneNode(true);
    const item = { file, row, state: 'reading', status: row.querySelector('[data-status]'),
      title: row.querySelector('input'), steps: row.querySelectorAll('[data-step]') };
    item.title.value = file.name.replace(/\.[^.]+$/, '').replace(/[_-]+/g, ' ').trim();
    item.title.setAttribute('aria-label', `${text.title}: ${file.name}`);
    row.querySelector('[data-name]').textContent = file.name;
    const remove = row.querySelector('button');
    remove.setAttribute('aria-label', `${text.remove}: ${file.name}`);
    remove.addEventListener('click', () => {
      if (item.state === 'working') return;
      items.splice(items.indexOf(item), 1);
      row.remove();
      refresh();
    });
    items.push(item);
    list.append(row);
    refresh();
    setStatus(item, 'reading', text.reading);
    try {
      const image = await open(file);
      item.row.querySelector('[data-size]').textContent = ` · ${size(file.size)} · ${image.width} × ${image.height}`;
      draw(image, row.querySelector('canvas'), 144, 108);
      image.close();
      setStatus(item, 'ready', text.ready);
    } catch {
      setStatus(item, 'refused', text.unreadable);
    }
    refresh();
  }
}

const size = (bytes) => new Intl.NumberFormat(document.documentElement.lang, { maximumFractionDigits: 1 }).format(bytes / 1e6) + ' ' + text.megabytes;

// ---- Exchanges with the server ----------------------------------------------------------------

const hex = (buffer) => Array.from(new Uint8Array(buffer), (b) => b.toString(16).padStart(2, '0')).join('');
const words = (value) => value.split(',').map((s) => s.trim()).filter(Boolean);

function settings() {
  const f = form.elements;
  return {
    tags: words(f.tags.value),
    series: [...new Set([f.series.value, f.new_series.value.trim()].filter(Boolean))],
    products: [...form.querySelectorAll('input[name=products]:checked')].map((i) => i.value),
    status: f.status.value,
  };
}

/** Asks for the tags of a photo already online (F-27). It runs beside the next uploads, one photo at
 * a time, and never makes them fail; after three silences in a row, it stops asking for this batch. */
function suggest(item, id, copy) {
  const show = (message) => { item.row.querySelector('[data-tags]').textContent = message; };
  suggesting++;
  show(text.tagsRunning);
  suggestions = suggestions.then(async () => {
    try {
      if (silent >= 3) throw new Error('the AI does not answer');
      const { suggested } = await call('suggest', { photo: id }, new Blob([copy], { type: 'image/jpeg' }));
      silent = 0;
      show(suggested ? text.tagsFound.replace('%1', suggested) : text.tagsNone);
    } catch {
      silent++;
      show(text.tagsFailed);
    } finally {
      suggesting--;
    }
  });
}

/** Copy for the AI: no watermark, which would skew the tags, no metadata, and under the size limit
 * of a form (1 MB). */
async function copyForAI(canvas) {
  for (const quality of [WEB_QUALITY, 0.6, 0.4]) {
    const bytes = await encode(canvas, quality);
    if (bytes.length < 900e3) return bytes;
  }
  return null;
}

async function publish(item, chosen, withTags) {
  setStatus(item, 'working', text.working);
  item.row.querySelector('a').hidden = true;
  item.title.disabled = true;
  const forSale = chosen.products.length > 0;
  for (const el of item.steps) if (el.dataset.step === 'print') el.hidden = !forSale;
  setStep(item, 'data');
  const source = new Uint8Array(await item.file.arrayBuffer());
  const meta = readMetadata(source);
  const digest = 'sha256:' + hex(await crypto.subtle.digest('SHA-256', source));
  const image = await open(item.file);
  const { width, height } = image;
  const plan = await call('presign', { widths: config.widths, print: forSale, clean: true,
    image: { source_hash: digest, source_digest: digest, taken_at: meta.takenAt, width, height } });

  setStep(item, 'sizes');
  const files = [];
  let copy = null;
  await webSizes(image, config, async (wanted, canvas, bytes) => {
    if (withTags && wanted === 1200) copy = await copyForAI(canvas).catch(() => null);
    if (wanted === Math.max(...config.widths)) files.push([plan.clean, await encode(canvas, CLEAN_QUALITY)]);
    files.push([plan.web[wanted], bytes]);
  });
  if (forSale) {
    setStep(item, 'print');
    files.push([plan.print, isPlainJPEG(source, meta.orientation) ? stripJPEG(source, true) : await encode(reduce(image, width, height), PRINT_QUALITY)]);
  }
  image.close();

  setStep(item, 'send');
  await Promise.all(files.map(([to, bytes]) => send(to, bytes, text.failed)));
  const { photo } = await call('publish', { source_hash: digest, source_digest: digest, title: item.title.value.trim() || item.file.name,
    taken_at: meta.takenAt, technical: meta.technical, width, height, web_key_prefix: plan.web_key_prefix, print_key: plan.print_key, clean_key: plan.clean_key, ...chosen });
  setStep(item, '');
  item.hidden = chosen.status === 'hidden';
  setStatus(item, 'done', chosen.status === 'hidden' ? text.hidden : text.done);
  link(item, photo.id, text.edit);
  if (copy) suggest(item, photo.id, copy);
}

function link(item, id, label) {
  show(item, root.dataset.photos + '/' + encodeURIComponent(id), label);
}
function show(item, href, label) {
  const a = item.row.querySelector('a');
  a.href = href;
  a.textContent = label;
  a.target = label === text.signIn ? '_blank' : '';
  a.hidden = false;
}

form.addEventListener('submit', async (event) => {
  event.preventDefault();
  if (working) return;
  working = true;
  refresh();
  const chosen = settings(), withTags = !!form.elements.suggest?.checked;
  silent = 0;
  await loadFont(config.watermark.text);
  // One photo at a time: a decoded image takes up to several hundred megabytes of memory.
  for (const item of items.filter((i) => i.state === 'ready' || i.state === 'failed')) {
    try {
      await publish(item, chosen, withTags);
    } catch (error) {
      item.title.disabled = false;
      setStep(item, '');
      for (const el of item.steps) el.dataset.on = '';
      if (error.existing) {
        setStatus(item, 'existing', text.existing);
        link(item, error.existing, text.edit);
      } else {
        setStatus(item, 'failed', error instanceof TypeError ? text.network : error instanceof TooLarge ? text.tooLarge : error.message);
      }
      if (error.signIn) show(item, root.dataset.login, text.signIn);
      if (error.stop) break;
    }
    refresh();
  }
  working = false;
  refresh();
});

picker.addEventListener('change', () => { add([...picker.files]); picker.value = ''; });
for (const name of ['dragenter', 'dragover']) drop.addEventListener(name, (e) => { e.preventDefault(); drop.classList.add('is-over'); });
for (const name of ['dragleave', 'drop']) drop.addEventListener(name, (e) => { e.preventDefault(); drop.classList.remove('is-over'); });
drop.addEventListener('drop', (e) => add([...e.dataTransfer.files]));
// A file dropped beside the box must not replace the page.
for (const name of ['dragover', 'drop']) window.addEventListener(name, (e) => e.preventDefault());
window.addEventListener('beforeunload', (e) => { if (working || suggesting) e.preventDefault(); });
root.hidden = false;
refresh();
