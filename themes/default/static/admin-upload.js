// Upload of photos from the administration (F-39). Everything happens in this browser: three
// reduced sizes, watermark, removal of metadata, and a print file if the photo is for sale. The
// files then go straight to the storage through signed addresses; the server processes no image.
import { readMetadata, stripJPEG, isPlainJPEG } from './photo-file.js';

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

const WEB_QUALITY = 0.8, PRINT_QUALITY = 0.92;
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

// ---- Images -----------------------------------------------------------------------------------

/** Decoded image, turned upright and converted to sRGB by the browser. */
const open = (file) => createImageBitmap(file, { imageOrientation: 'from-image' });

/** Thumbnail filling the canvas, cropped at the center. */
function draw(image, canvas, w, h) {
  canvas.width = w; canvas.height = h;
  const k = Math.max(w / image.width, h / image.height);
  const ctx = canvas.getContext('2d');
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(image, (w - image.width * k) / 2, (h - image.height * k) / 2, image.width * k, image.height * k);
}

/** Reduction by successive halves: a single large step would lose fine details. */
function reduce(source, w, h) {
  let current = source, cw = source.width, ch = source.height;
  do {
    cw = Math.max(w, Math.ceil(cw / 2)); ch = cw === w ? h : Math.max(h, Math.ceil(ch / 2));
    const canvas = document.createElement('canvas');
    canvas.width = cw; canvas.height = ch;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error(text.tooLarge);
    ctx.fillStyle = '#fff'; // transparent PNG: a JPEG has no transparency
    ctx.fillRect(0, 0, cw, ch);
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(current, 0, 0, cw, ch);
    current = canvas;
  } while (cw > w);
  return current;
}

/** Same watermark as the command line: translucent white over a light shadow, 2.2% of the width. */
function stamp(canvas, mark) {
  const ctx = canvas.getContext('2d'), w = canvas.width, h = canvas.height;
  const px = Math.max(11, w * 0.022), margin = Math.max(6, Math.floor(w / 60)), shadow = Math.max(1, Math.floor(px / 18));
  ctx.font = `500 ${px}px ${getComputedStyle(document.body).fontFamily}`;
  ctx.textBaseline = 'alphabetic';
  const m = ctx.measureText(mark.text);
  const ascent = m.fontBoundingBoxAscent, height = ascent + m.fontBoundingBoxDescent;
  let x = w - margin - m.width, y = h - margin - height;
  if (mark.position === 'center') { x = (w - m.width) / 2; y = (h - height) / 2; }
  if (mark.position.endsWith('left')) x = margin;
  if (mark.position.startsWith('top')) y = margin;
  ctx.fillStyle = `rgba(0,0,0,${mark.opacity / 2})`;
  ctx.fillText(mark.text, x + shadow, y + ascent + shadow);
  ctx.fillStyle = `rgba(255,255,255,${mark.opacity})`;
  ctx.fillText(mark.text, x, y + ascent);
}

async function encode(canvas, quality) {
  const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', quality));
  if (!blob || blob.type !== 'image/jpeg') throw new Error(text.tooLarge);
  return stripJPEG(new Uint8Array(await blob.arrayBuffer()));
}

// ---- Exchanges with the server ----------------------------------------------------------------

/** Reads this page again: the visit keeps the session open and, after a new sign-in in another tab,
 * gives the form its new key. False if nobody is signed in. */
async function renew() {
  seen = Date.now();
  const reply = await fetch(root.dataset.action);
  const field = new DOMParser().parseFromString(await reply.text(), 'text/html').querySelector('#upload-form [name=csrf]');
  if (!reply.ok || !field) return false;
  form.elements.csrf.value = field.value;
  return true;
}
// Giving titles to a long list sends nothing to the server, which would close the session.
let seen = Date.now();
form.addEventListener('input', () => { if (Date.now() - seen > 5 * 60e3) renew().catch(() => {}); });

async function call(action, payload, file) {
  const post = () => {
    const body = file ? new FormData() : new URLSearchParams();
    body.set('csrf', form.elements.csrf.value);
    body.set('payload', JSON.stringify(payload));
    if (file) body.set('file', file);
    return fetch(`${root.dataset.action}/${action}`, { method: 'POST', body });
  };
  let reply = await post();
  if ((reply.status === 401 || reply.status === 403) && await renew()) reply = await post();
  if (reply.status === 401 || reply.status === 403) throw Object.assign(new Error(text.expired), { stop: true, signIn: true });
  const data = await reply.json().catch(() => ({}));
  if (!reply.ok) {
    if (data.error) console.warn(data.error); // technical reason, in English
    throw Object.assign(new Error(text.failed), { existing: data.existing });
  }
  return data;
}

async function send(to, bytes) {
  const reply = await fetch(to.url, { method: to.method, headers: to.headers, body: bytes });
  if (!reply.ok) throw new Error(text.failed);
}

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
  const plan = await call('presign', { widths: config.widths, print: forSale,
    image: { source_hash: digest, source_digest: digest, taken_at: meta.takenAt, width, height } });

  setStep(item, 'sizes');
  const files = [];
  const widths = [...config.widths].sort((a, b) => b - a);
  let current = image, copy = null;
  for (const wanted of widths) {
    const w = Math.min(wanted, width), h = Math.floor((height * w + Math.floor(width / 2)) / width);
    current = reduce(current, w, h);
    if (withTags && wanted === 1200) copy = await copyForAI(current).catch(() => null);
    const marked = document.createElement('canvas'); // the next size starts from an unmarked image
    marked.width = w; marked.height = h;
    marked.getContext('2d').drawImage(current, 0, 0);
    stamp(marked, config.watermark);
    files.push([plan.web[wanted], await encode(marked, WEB_QUALITY)]);
  }
  if (forSale) {
    setStep(item, 'print');
    files.push([plan.print, isPlainJPEG(source, meta.orientation) ? stripJPEG(source, true) : await encode(reduce(image, width, height), PRINT_QUALITY)]);
  }
  image.close();

  setStep(item, 'send');
  await Promise.all(files.map(([to, bytes]) => send(to, bytes)));
  const { photo } = await call('publish', { source_hash: digest, source_digest: digest, title: item.title.value.trim() || item.file.name,
    taken_at: meta.takenAt, technical: meta.technical, width, height, web_key_prefix: plan.web_key_prefix, print_key: plan.print_key, ...chosen });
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
  await document.fonts.load(`500 40px ${getComputedStyle(document.body).fontFamily}`, config.watermark.text).catch(() => {});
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
        setStatus(item, 'failed', error instanceof TypeError ? text.network : error.message);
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
