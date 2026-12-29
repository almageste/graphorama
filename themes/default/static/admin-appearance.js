// Appearance editor (F-65): saves the draft at each change and keeps the preview in step. The
// server decides everything (values, messages, contrast); without this script, the same form works
// page by page.
(() => {
  const form = document.getElementById('appearance');
  const $ = (id) => document.getElementById(id);
  const frame = $('editor-frame'), preview = frame.querySelector('iframe');
  const undo = $('editor-undo'), compare = $('editor-compare'), publish = $('editor-publish'), confirmBox = $('editor-confirm');
  const caption = $('editor-caption'), error = $('editor-error');
  const pages = [...document.querySelectorAll('.editor__tools a[data-page]')];
  let page = 'home', live = false, history = [], last = snapshot(), lastField = '';

  // ---- State of the form ----

  function fields() {
    return [...form.elements].filter((el) => el.name && !['csrf', 'apply', 'action', 'theme'].includes(el.name));
  }
  function snapshot() {
    const values = {};
    for (const el of fields()) {
      if (el.type === 'checkbox') values[el.name] = el.checked ? el.value : '';
      else if (el.type !== 'radio' || el.checked) values[el.name] = el.value;
    }
    return values;
  }
  function restore(values) {
    for (const el of fields()) {
      if (!(el.name in values)) continue;
      if (el.type === 'checkbox' || el.type === 'radio') el.checked = el.value === values[el.name];
      else if (el.value !== values[el.name]) el.value = values[el.name];
    }
    nameFonts();
  }
  /** Remembers the state before a change; typing in one field counts as a single change. */
  function remember(field) {
    if (field && field === lastField) return;
    history.push(last);
    history = history.slice(-50);
    lastField = field;
    undo.disabled = false;
  }

  // ---- Lists of fonts: radio buttons in a <details>, each shown in its own font ----

  const fontLists = [...form.querySelectorAll('.fonts')];
  /** Shows the chosen font on each closed list. */
  function nameFonts() {
    for (const list of fontLists) {
      const chosen = list.querySelector(':checked');
      if (!chosen) continue;
      const option = chosen.closest('label'), summary = list.querySelector('summary');
      for (const part of ['.fonts__sample', '.fonts__name']) summary.querySelector(part).replaceWith(option.querySelector(part).cloneNode(true));
      summary.setAttribute('aria-label', summary.dataset.label + ', ' + option.querySelector('.fonts__name').textContent);
    }
  }
  for (const list of fontLists) {
    const close = () => { list.open = false; list.querySelector('summary').focus(); };
    list.addEventListener('toggle', () => { if (list.open) list.querySelector(':checked')?.focus(); });
    // The arrows try the fonts one after the other; a click, Enter or Escape closes the list.
    list.addEventListener('click', (e) => { if (e.target.closest('label') && e.target.type !== 'radio') setTimeout(close); });
    list.addEventListener('keydown', (e) => {
      if (!list.open || !(e.key === 'Escape' || (e.key === 'Enter' && e.target.type === 'radio'))) return;
      e.preventDefault();
      close();
    });
  }
  // On click, not before: closing a list moves what is below it.
  document.addEventListener('click', (e) => { for (const list of fontLists) if (!list.contains(e.target)) list.open = false; });

  // ---- Draft ----

  let timer = 0, sending = null, again = null;

  function save(apply = '') {
    clearTimeout(timer);
    if (sending) { again = apply || again || ' '; return sending; }
    const body = new URLSearchParams(new FormData(form));
    if (apply.trim()) body.set('apply', apply);
    return send(form.getAttribute('action'), body, Boolean(apply.trim()));
  }

  function send(url, body, applied) {
    sending = fetch(url, { method: 'POST', headers: { Accept: 'application/json' }, body })
      .then(async (reply) => {
        if (reply.status === 401 || reply.status === 403) { location.reload(); return; }
        if (!(reply.headers.get('Content-Type') || '').startsWith('application/json')) throw new Error();
        show(await reply.json(), applied);
      })
      .catch(() => { error.textContent = form.dataset.confirm; error.hidden = false; })
      .finally(() => {
        sending = null;
        if (again) { const next = again; again = null; save(next); }
      });
    return sending;
  }

  function show(state, applied) {
    error.textContent = state.error || '';
    error.hidden = !state.error;
    if (state.error) return;
    if (applied && !again) restore(state.values);
    last = snapshot();
    for (const el of form.querySelectorAll('[name=apply]')) {
      if (!['fix', 'icon:none'].includes(el.value)) el.setAttribute('aria-pressed', state.selected.includes(el.value));
    }
    for (const el of form.querySelectorAll('[data-summary]')) el.textContent = state.summaries[el.dataset.summary];
    for (const [id, note] of Object.entries(state.notes)) $(id).textContent = note;
    $('editor-logo-lost').hidden = !state.logo_lost;
    $('editor-logo').hidden = !state.logo_url;
    if (state.logo_url) $('editor-logo').src = state.logo_url;
    for (const el of form.querySelectorAll('[data-icon]')) if (el.getAttribute('src') !== state.icon_url) el.src = state.icon_url;
    $('icon-remove').hidden = !state.values.icon;
    $('editor-status').textContent = state.status;
    if ($('editor-verdict')) {
      $('editor-verdict').textContent = state.verdict || '';
      $('editor-readable').hidden = !state.readable;
      $('editor-unreadable').hidden = state.readable;
    }
    $('editor-changes').textContent = state.changed_list || '';
    $('editor-discard').disabled = compare.disabled = !state.changed;
    publish.disabled = !state.changed || !state.readable;
    if (publish.disabled) confirmBox.hidden = true;
    const removed = $('editor-removed');
    removed.hidden = state.removed.length === 0;
    removed.querySelector('ul').replaceChildren(...state.removed.map((text) => Object.assign(document.createElement('li'), { textContent: text })));
    refresh(state);
  }

  // ---- Preview ----

  /** Layout of the pages: a change needs the whole page again, not only its style sheet. */
  const structure = () => ['gallery_layout', 'photo_layout'].map((n) => last[n]).join();
  let shown = structure();

  /** Texts of the page: only the parts that hold them are replaced, without loading it again. */
  const texts = () => ['name', 'subtitle', 'tagline', 'intro', 'header', 'logo', 'logo_size'].map((n) => last[n]).join('\n');
  let written = texts(), copies = 0;
  async function rewrite() {
    const copy = ++copies, selectors = ['.site-name', '.home-intro', '.intro-empty'];
    const reply = await fetch(address());
    const next = new DOMParser().parseFromString(await reply.text(), 'text/html'), doc = preview.contentDocument;
    if (copy !== copies || live) return;
    const pairs = selectors.map((s) => [doc.querySelector(s), next.querySelector(s)]);
    if (!reply.ok || pairs.some(([a, b]) => !a !== !b)) { load(); return; }
    for (const [a, b] of pairs) if (a) a.replaceWith(doc.adoptNode(b));
  }

  function refresh(state) {
    const doc = preview.contentDocument;
    const rewritten = written !== texts();
    written = texts();
    if (live || !doc || !doc.body || shown !== structure()) { shown = structure(); load(); return; }
    if (rewritten) rewrite().catch(() => load());
    const old = doc.querySelector('link[data-portfolio-style]');
    if (old && old.getAttribute('href') === state.style) return;
    // The new sheet is loaded before the old one leaves: no flash.
    const link = doc.createElement('link');
    link.rel = 'stylesheet';
    link.href = state.style;
    link.dataset.portfolioStyle = '';
    link.addEventListener('load', () => { for (const el of doc.querySelectorAll('link[data-portfolio-style]')) if (el !== link && link.isConnected) el.remove(); });
    doc.head.append(link);
  }

  const address = () => pages.find((a) => a.dataset.page === page).getAttribute('href') + (live ? '?live' : '');

  let scroll = 0;
  function load({ keep = true } = {}) {
    scroll = keep && preview.contentWindow ? preview.contentWindow.scrollY : 0;
    preview.contentWindow.location.replace(address());
  }
  function setPage(name) {
    if (!pages.some((a) => a.dataset.page === name)) return;
    const same = name === page;
    page = name;
    for (const a of pages) a.classList.toggle('is-on', a.dataset.page === page);
    for (const a of pages) a.toggleAttribute('aria-current', a.dataset.page === page);
    if (!same) load({ keep: false });
  }
  function setLive(on) {
    if (live === on) return;
    live = on;
    compare.setAttribute('aria-pressed', live);
    compare.textContent = live ? compare.dataset.draft : compare.dataset.live;
    caption.textContent = live ? caption.dataset.live : caption.dataset.draft;
    load();
  }

  /** What a click in the preview opens: part of the page, section of the editor. */
  const zones = [['.site-name', 'logo'], ['.home-intro, .intro-empty', 'texts'], ['.photo-grid, .photo-band, .photo-details, .toolbar', 'pages'], ['.carousel, .recent, .series-list, .page-head', 'style']];

  preview.addEventListener('load', prepare);
  function prepare() {
    const doc = preview.contentDocument;
    if (!doc || !doc.body || doc.documentElement.dataset.ready) return;
    doc.documentElement.dataset.ready = '1';
    preview.contentWindow.scrollTo(0, scroll);
    doc.addEventListener('submit', (e) => e.preventDefault(), true);
    doc.addEventListener('click', (e) => {
      if (e.target.closest('summary')) return;
      e.preventDefault();
      e.stopPropagation();
      const zone = zones.find(([selector]) => e.target.closest(selector));
      const section = zone && ($('section-' + zone[1]) || $('section-style'));
      if (!section) return;
      setLive(false);
      section.open = true;
      section.scrollIntoView({ block: 'nearest', behavior: 'smooth' });
      section.querySelector('summary').focus({ preventScroll: true });
    }, true);
  }

  /** The page is laid out at the width of the real screen, then reduced to the frame. */
  const widths = { computer: 1180, phone: 390 };
  function fit() {
    const width = widths[frame.dataset.device], scale = frame.clientWidth / width;
    preview.style.width = width + 'px';
    preview.style.height = frame.clientHeight / scale + 'px';
    preview.style.transform = `scale(${scale})`;
  }
  function setDevice(name) {
    frame.dataset.device = name;
    for (const b of document.querySelectorAll('[data-device].segment')) {
      b.classList.toggle('is-on', b.dataset.device === name);
      b.setAttribute('aria-pressed', b.dataset.device === name);
    }
    fit();
  }
  new ResizeObserver(fit).observe(frame);

  // ---- Events ----

  form.addEventListener('input', (e) => {
    if (e.target.name === 'theme') return;
    remember(['radio', 'checkbox', 'select-one'].includes(e.target.type) ? '' : e.target.name);
    last = snapshot();
    if (e.target.closest('.fonts')) nameFonts();
    const layout = e.target.closest('[data-page]');
    setLive(false);
    if (layout) setPage(layout.dataset.page);
    clearTimeout(timer);
    timer = setTimeout(save, e.target.tagName === 'TEXTAREA' || e.target.type === 'text' ? 500 : 120);
  });
  form.addEventListener('change', (e) => {
    lastField = '';
    if (e.target.name === 'theme') form.requestSubmit(form.querySelector('[value=save]'));
  });
  form.addEventListener('submit', (e) => {
    const button = e.submitter;
    if (!button) return;
    if (button.name === 'apply') {
      e.preventDefault();
      remember('');
      setLive(false);
      save(button.value);
    } else if (button === publish) {
      e.preventDefault();
      setLive(false);
      save().then(() => {
        if (publish.disabled || !error.hidden) return;
        confirmBox.hidden = false;
        confirmBox.querySelector('[value=publish]').focus();
      });
    }
  });

  /** Biggest useful picture: the server reduces it anyway, this only spares the sending. */
  const sendPicture = (name, box) => $(name + '-file').addEventListener('change', async (e) => {
    const file = e.target.files[0], other = $(name + '-form');
    e.target.value = '';
    if (!file) return;
    let blob = file;
    try {
      const image = await createImageBitmap(file);
      const scale = Math.min(1, box.width / image.width, box.height / image.height);
      const canvas = Object.assign(document.createElement('canvas'), { width: Math.max(1, Math.round(image.width * scale)), height: Math.max(1, Math.round(image.height * scale)) });
      const context = canvas.getContext('2d');
      context.imageSmoothingQuality = 'high';
      context.drawImage(image, 0, 0, canvas.width, canvas.height);
      blob = await new Promise((done) => canvas.toBlob(done, 'image/png'));
    } catch { /* not a picture: the server says so */ }
    while (sending) await sending;
    await save();
    remember('');
    setLive(false);
    const body = new FormData(other);
    body.set('file', blob, name + '.png');
    await send(other.getAttribute('action'), body, true);
  });
  sendPicture('logo', { width: 800, height: 240 });
  sendPicture('icon', { width: 192, height: 192 });
  $('look-file').addEventListener('change', async () => {
    while (sending) await sending;
    $('look-form').submit();
  });
  form.addEventListener('change', (e) => {
    // “Logo” without any picture yet: choosing one is the next step.
    if (e.target.name === 'header' && e.target.value === 'logo' && !form.elements.logo.value) $('logo-file').click();
  });
  $('editor-cancel').addEventListener('click', (e) => { e.preventDefault(); confirmBox.hidden = true; publish.focus(); });
  undo.addEventListener('click', () => {
    restore(history.pop());
    last = snapshot();
    lastField = '';
    undo.disabled = history.length === 0;
    setLive(false);
    save();
  });
  compare.addEventListener('click', () => setLive(!live));
  for (const a of pages) a.addEventListener('click', (e) => { e.preventDefault(); setPage(a.dataset.page); });
  for (const b of document.querySelectorAll('[data-device].segment')) b.addEventListener('click', () => setDevice(b.dataset.device));

  undo.hidden = compare.hidden = $('editor-devices').hidden = false;
  caption.textContent = caption.dataset.draft;
  form.classList.add('is-live');
  setDevice(window.innerWidth < 720 ? 'phone' : 'computer');
  prepare();
})();
