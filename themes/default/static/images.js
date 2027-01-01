// Preparation of the images in this browser, shared by the upload of photos (F-39) and by the
// pictures of a book (F-44): reduced sizes, watermark, removal of metadata.
import { stripJPEG } from './photo-file.js';

export const WEB_QUALITY = 0.8;
/** Private copy without a watermark, from which the server makes the web files again (F-93). */
export const CLEAN_QUALITY = 0.94;

/** The browser cannot hold an image of this size. */
export class TooLarge extends Error {}

/** Decoded image, turned upright and converted to sRGB by the browser. */
export const open = (file) => createImageBitmap(file, { imageOrientation: 'from-image' });

/** Thumbnail filling the canvas, cropped at the center. */
export function draw(image, canvas, w, h) {
  canvas.width = w; canvas.height = h;
  const k = Math.max(w / image.width, h / image.height);
  const ctx = canvas.getContext('2d');
  ctx.imageSmoothingQuality = 'high';
  ctx.drawImage(image, (w - image.width * k) / 2, (h - image.height * k) / 2, image.width * k, image.height * k);
}

/** Reduction by successive halves: a single large step would lose fine details. */
export function reduce(source, w, h) {
  let current = source, cw = source.width, ch = source.height;
  do {
    cw = Math.max(w, Math.ceil(cw / 2)); ch = cw === w ? h : Math.max(h, Math.ceil(ch / 2));
    const canvas = document.createElement('canvas');
    canvas.width = cw; canvas.height = ch;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new TooLarge();
    ctx.fillStyle = '#fff'; // transparent PNG: a JPEG has no transparency
    ctx.fillRect(0, 0, cw, ch);
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(current, 0, 0, cw, ch);
    current = canvas;
  } while (cw > w);
  return current;
}

/** Same watermark as the command line (internal/adapters/imaging/watermark.go): translucent white over
    a light shadow, 2.2% of the width at the normal size. A text too wide is reduced until it fits. */
export function stamp(canvas, mark) {
  const ctx = canvas.getContext('2d'), w = canvas.width, h = canvas.height;
  const size = mark.size || 1, margin = Math.max(6, Math.floor(w / 60)), room = w - 2 * margin;
  const family = getComputedStyle(document.body).fontFamily;
  let px = Math.max(11, w * 0.022 * size);
  const measure = () => { ctx.font = `500 ${px}px ${family}`; return ctx.measureText(mark.text); };
  ctx.textBaseline = 'alphabetic';
  let m = measure();
  if (m.width > room && room > 0) { px *= room / m.width; m = measure(); }
  const ascent = m.fontBoundingBoxAscent, height = ascent + m.fontBoundingBoxDescent, shadow = Math.max(1, Math.floor(px / 18));
  const write = (x, y) => {
    ctx.fillStyle = `rgba(0,0,0,${mark.opacity / 2})`;
    ctx.fillText(mark.text, x + shadow, y + ascent + shadow);
    ctx.fillStyle = `rgba(255,255,255,${mark.opacity})`;
    ctx.fillText(mark.text, x, y + ascent);
  };
  if (mark.position === 'repeated') { repeat(ctx, w, h, m.width, height, size, write); return; }
  let x = w - margin - m.width, y = h - margin - height;
  if (mark.position === 'center') { x = (w - m.width) / 2; y = (h - height) / 2; }
  if (mark.position.endsWith('left')) x = margin;
  if (mark.position.startsWith('top')) y = margin;
  write(x, y);
}

/** Slanted lines of marks over the whole image, every other one shifted by half a step. */
function repeat(ctx, w, h, markWidth, markHeight, size, write) {
  const gap = w * 0.08 * size, stepX = markWidth + gap, stepY = markHeight + gap;
  const reach = Math.hypot(w, h) / 2, rows = Math.floor(reach / stepY) + 1, cols = Math.floor(reach / stepX) + 2;
  ctx.save();
  ctx.translate(w / 2, h / 2);
  ctx.rotate(-Math.PI / 6);
  for (let row = -rows; row <= rows; row++) {
    for (let col = -cols; col <= cols; col++) {
      write(col * stepX - markWidth / 2 + (row % 2 ? stepX / 2 : 0), row * stepY - markHeight / 2);
    }
  }
  ctx.restore();
}

export async function encode(canvas, quality) {
  const blob = await new Promise((resolve) => canvas.toBlob(resolve, 'image/jpeg', quality));
  if (!blob || blob.type !== 'image/jpeg') throw new TooLarge();
  return stripJPEG(new Uint8Array(await blob.arrayBuffer()));
}

/** Loads the font of the watermark before the first stamp. */
export const loadFont = (text) => document.fonts.load(`500 40px ${getComputedStyle(document.body).fontFamily}`, text).catch(() => {});

/** Prepares the web sizes of an image; each one is given to use(width wanted, unmarked canvas, JPEG). */
export async function webSizes(image, config, use) {
  const { width, height } = image;
  let current = image;
  for (const wanted of [...config.widths].sort((a, b) => b - a)) {
    const w = Math.min(wanted, width), h = Math.floor((height * w + Math.floor(width / 2)) / width);
    current = reduce(current, w, h);
    const marked = document.createElement('canvas'); // the next size starts from an unmarked image
    marked.width = w; marked.height = h;
    marked.getContext('2d').drawImage(current, 0, 0);
    stamp(marked, config.watermark);
    await use(wanted, current, await encode(marked, WEB_QUALITY));
  }
}
