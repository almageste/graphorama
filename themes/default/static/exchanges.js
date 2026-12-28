// Exchanges of the scripts of the administration with the server: forms protected by the key of the
// session (S-03), and files sent straight to the storage through signed addresses.

/** root carries data-action (address of the page) and the translated messages data-expired and
 * data-failed; form is the form that holds the key. */
export function exchanges(root, form) {
  const text = root.dataset;
  let seen = Date.now();

  /** Reads this page again: the visit keeps the session open and, after a new sign-in in another tab,
   * gives the form its new key. False if nobody is signed in. */
  async function renew() {
    seen = Date.now();
    const reply = await fetch(text.action);
    const field = new DOMParser().parseFromString(await reply.text(), 'text/html').querySelector(`#${form.id} [name=csrf]`);
    if (!reply.ok || !field) return false;
    form.elements.csrf.value = field.value;
    return true;
  }
  // Typing for a long time sends nothing to the server, which would close the session.
  form.addEventListener('input', () => { if (Date.now() - seen > 5 * 60e3) renew().catch(() => {}); });

  async function call(action, payload, file) {
    const post = () => {
      const body = file ? new FormData() : new URLSearchParams();
      body.set('csrf', form.elements.csrf.value);
      body.set('payload', JSON.stringify(payload));
      if (file) body.set('file', file);
      return fetch(`${text.action}/${action}`, { method: 'POST', body });
    };
    let reply = await post();
    if ((reply.status === 401 || reply.status === 403) && await renew()) reply = await post();
    if (reply.status === 401 || reply.status === 403) throw Object.assign(new Error(text.expired), { stop: true, signIn: true });
    const data = await reply.json().catch(() => ({}));
    if (!reply.ok) {
      if (data.error) console.warn(data.error); // technical reason, in English
      throw Object.assign(new Error(data.message || text.failed), { existing: data.existing });
    }
    return data;
  }

  return { call };
}

/** Sends a file to a signed address. progress, if given, receives the share already sent, 0 to 1. */
export function send(to, body, failed, progress) {
  return new Promise((resolve, reject) => {
    const request = new XMLHttpRequest(); // fetch does not tell what was sent
    request.open(to.method, to.url);
    for (const [name, value] of Object.entries(to.headers)) request.setRequestHeader(name, value);
    if (progress) request.upload.addEventListener('progress', (e) => { if (e.lengthComputable) progress(e.loaded / e.total); });
    request.addEventListener('load', () => (request.status >= 200 && request.status < 300 ? resolve() : reject(new Error(failed))));
    request.addEventListener('error', () => reject(new TypeError('network')));
    request.send(body);
  });
}
