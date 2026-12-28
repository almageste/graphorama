// Page of a photo book (F-44): its pictures are prepared in this browser like those of a photo, its
// PDF goes as it is to the private storage. Every change refreshes the two sections without touching
// the details being typed.
import { TooLarge, open, loadFont, webSizes } from './images.js';
import { exchanges, send } from './exchanges.js';

const root = document.getElementById('book');
const config = JSON.parse(root.dataset.config);
const text = root.dataset; // translated messages
const details = document.getElementById('book-form');
const { call } = exchanges(root, details);
let working = false;

/** Shows the pictures and the PDF of another version of this page, with its error if any. */
function show(html, status) {
  const page = new DOMParser().parseFromString(html, 'text/html');
  for (const id of ['book-pictures', 'book-file']) {
    const fresh = page.getElementById(id);
    if (!fresh) throw new Error(text.expired);
    document.getElementById(id).replaceChildren(...fresh.childNodes);
  }
  details.elements.csrf.value = page.querySelector('#book-form [name=csrf]').value;
  const error = page.querySelector('.admin-error:not(noscript *)'); // a parsed page shows its noscript
  say(status, error ? error.textContent : '', !!error);
}

const refresh = async (status) => show(await (await fetch(text.action)).text(), status);

function say(status, message, failed = false) {
  const el = document.getElementById(status);
  el.textContent = message;
  el.dataset.state = failed ? 'failed' : '';
}

async function run(status, work) {
  if (working) return;
  working = true;
  root.setAttribute('aria-busy', 'true');
  let failure = '';
  try {
    await work();
  } catch (error) {
    failure = error instanceof TypeError ? text.network : error instanceof TooLarge ? text.tooLarge : error.message;
  }
  // What was sent before a failure is in the book: it shows too.
  await refresh(status).catch(() => {});
  if (failure) say(status, failure, true);
  working = false;
  root.removeAttribute('aria-busy');
}

async function addPictures(files) {
  await loadFont(config.watermark.text);
  for (const [i, file] of files.entries()) {
    say('pictures-status', text.picture.replace('%1', i + 1).replace('%2', files.length));
    const image = await open(file).catch(() => { throw new Error(`${file.name}: ${text.unreadable}`); });
    const { width, height } = image;
    const plan = await call('presign', {});
    const sizes = [];
    await webSizes(image, config, (wanted, _, bytes) => { sizes.push([plan.web[wanted], bytes]); });
    image.close();
    await Promise.all(sizes.map(([to, bytes]) => send(to, bytes, text.failed)));
    await call('picture', { web_key_prefix: plan.web_key_prefix, width, height });
  }
}

async function setFile(file) {
  if (file.size > text.maxBytes) throw new Error(text.fileTooLarge);
  say('file-status', text.sending.replace('%1', 0));
  const plan = await call('presign', { file: true });
  await send(plan.file, file, text.failed, (share) => {
    say('file-status', share < 1 ? text.sending.replace('%1', Math.floor(share * 100)) : text.checking);
  });
  say('file-status', text.checking);
  await call('file', { key: plan.key, name: file.name });
}

root.addEventListener('change', (event) => {
  const files = [...(event.target.files || [])];
  if (!files.length) return;
  if (event.target.id === 'book-add-pictures') run('pictures-status', () => addPictures(files));
  if (event.target.id === 'book-add-file') run('file-status', () => setFile(files[0]));
  event.target.value = '';
});

// The buttons of the two sections answer without leaving the page: the details being typed stay.
root.addEventListener('submit', (event) => {
  const form = event.target;
  event.preventDefault();
  if (working) return;
  const status = form.closest('#book-file') ? 'file-status' : 'pictures-status';
  fetch(event.submitter?.getAttribute('formaction') || form.action, { method: 'POST', body: new URLSearchParams(new FormData(form, event.submitter)) })
    .then(async (reply) => show(await reply.text(), status))
    .catch((error) => say(status, error instanceof TypeError ? text.network : error.message, true));
});

window.addEventListener('beforeunload', (event) => { if (working) event.preventDefault(); });
