// Reading and cleaning of a photo file, without any dependency on the page (F-39): shooting data,
// removal of metadata. The same rules as the command line (internal/adapters/exif): a Go test runs
// both on the same files and compares the results.

const ASCII = 2, SHORT = 3, LONG = 4, RATIONAL = 5, SRATIONAL = 10, FLOAT = 11, DOUBLE = 12;
const TYPE_SIZE = { 1: 1, 2: 1, 3: 2, 4: 4, 5: 8, 6: 1, 7: 1, 8: 2, 9: 4, 10: 8, 11: 4, 12: 8 };

/** Segments of a JPEG header, up to the image data. */
function* segments(bytes) {
  if (bytes[0] !== 0xff || bytes[1] !== 0xd8) return;
  let i = 2;
  while (i + 4 <= bytes.length && bytes[i] === 0xff) {
    const marker = bytes[i + 1];
    if (marker === 0xff) { i++; continue; }
    if (marker === 0x01 || (marker >= 0xd0 && marker <= 0xd7)) { i += 2; continue; }
    if (marker === 0xda || marker === 0xd9) { yield { marker, start: i, end: bytes.length }; return; }
    const end = i + 2 + ((bytes[i + 2] << 8) | bytes[i + 3]);
    if (end > bytes.length || end < i + 4) return;
    yield { marker, start: i, end };
    i = end;
  }
}

const startsWith = (bytes, at, text) => {
  for (let k = 0; k < text.length; k++) if (bytes[at + k] !== text.charCodeAt(k)) return false;
  return true;
};

/** TIFF block holding the EXIF data: in a JPEG segment, or anywhere at the start of another format (HEIC, WebP). */
function exifBlock(bytes) {
  if (bytes[0] === 0xff && bytes[1] === 0xd8) {
    for (const s of segments(bytes)) {
      if (s.marker === 0xe1 && startsWith(bytes, s.start + 4, 'Exif\0\0')) return bytes.subarray(s.start + 10, s.end);
    }
    return null;
  }
  const limit = Math.min(bytes.length - 14, 4 << 20);
  for (let i = 0; i < limit; i++) {
    if (bytes[i] === 0x45 && startsWith(bytes, i, 'Exif\0\0') && (startsWith(bytes, i + 6, 'II*\0') || startsWith(bytes, i + 6, 'MM\0*'))) {
      return bytes.subarray(i + 6);
    }
  }
  return null;
}

/** Entries of an IFD, by tag. Values outside the block are ignored. */
function readIFD(view, little, offset) {
  const out = new Map();
  if (offset < 8 || offset + 2 > view.byteLength) return out;
  const count = view.getUint16(offset, little);
  for (let k = 0; k < count; k++) {
    const e = offset + 2 + 12 * k;
    if (e + 12 > view.byteLength) break;
    const type = view.getUint16(e + 2, little), n = view.getUint32(e + 4, little);
    const total = (TYPE_SIZE[type] || 0) * n;
    if (!total) continue;
    const at = total <= 4 ? e + 8 : view.getUint32(e + 8, little);
    if (at + total > view.byteLength) continue;
    out.set(view.getUint16(e, little), { type, at, total });
  }
  return out;
}

const round1 = (v) => Math.round(v * 10) / 10;

/** Shutter speed as a photographer writes it: "1/250", "0.4", "15". */
function formatShutter(v) {
  if (v < 1) {
    const inv = 1 / v;
    if (Math.abs(inv - Math.round(inv)) < 0.05 * inv || inv >= 10) return '1/' + Math.round(inv);
  }
  return String(round1(v));
}

/** "Panasonic" + "DC-G9" gives "Panasonic DC-G9"; "Canon" + "Canon EOS R6" stays "Canon EOS R6". */
function joinMake(make, model) {
  if (!model) return make;
  const first = make.split(/\s+/)[0];
  if (!first || model.toLowerCase().startsWith(first.toLowerCase())) return model;
  return make + ' ' + model;
}

/** Local time of the shot, in the RFC 3339 format; without a time zone, as if it were UTC. */
function formatDate(date, offset) {
  const m = /^(\d{4}):(\d{2}):(\d{2}) (\d{2}):(\d{2}):(\d{2})/.exec(date);
  if (!m || +m[1] < 1900) return null;
  const wall = `${m[1]}-${m[2]}-${m[3]}T${m[4]}:${m[5]}:${m[6]}`;
  const check = new Date(wall + 'Z');
  if (Number.isNaN(check.getTime()) || check.toISOString().slice(0, 19) !== wall) return null;
  return wall + (/^[+-]\d{2}:\d{2}$/.test(offset) && offset !== '+00:00' ? offset : 'Z');
}

/**
 * Shooting data of a photo. The GPS position is never read: only its presence is known.
 * @param {Uint8Array} bytes content of the file
 */
export function readMetadata(bytes) {
  const out = { orientation: 0, takenAt: null, technical: {}, hasGPS: false };
  const block = exifBlock(bytes);
  if (!block || block.length < 8) return out;
  const view = new DataView(block.buffer, block.byteOffset, block.byteLength);
  const little = block[0] === 0x49;
  if (view.getUint16(2, little) !== 42) return out;

  const text = (e) => e && e.type === ASCII
    ? new TextDecoder().decode(block.subarray(e.at, e.at + e.total)).replace(/[\0 ]+$/, '').trim() : '';
  const integer = (e) => !e ? 0 : e.type === SHORT ? view.getUint16(e.at, little) : e.type === LONG ? view.getUint32(e.at, little) : 0;
  const number = (e) => {
    let v = 0;
    switch (e && e.type) {
      case RATIONAL: v = view.getUint32(e.at, little) / view.getUint32(e.at + 4, little); break;
      case SRATIONAL: v = view.getInt32(e.at, little) / view.getInt32(e.at + 4, little); break;
      case FLOAT: v = view.getFloat32(e.at, little); break;
      case DOUBLE: v = view.getFloat64(e.at, little); break;
    }
    return Number.isFinite(v) && v > 0 && v <= 1e6 ? v : 0;
  };

  const ifd0 = readIFD(view, little, view.getUint32(4, little));
  const sub = ifd0.has(0x8769) ? readIFD(view, little, integer(ifd0.get(0x8769))) : new Map();
  const orientation = integer(ifd0.get(0x0112));
  if (orientation >= 1 && orientation <= 8) out.orientation = orientation;
  out.hasGPS = ifd0.has(0x8825);
  const t = {
    camera: joinMake(text(ifd0.get(0x010f)), text(ifd0.get(0x0110))),
    lens: joinMake(text(sub.get(0xa433)), text(sub.get(0xa434))),
    focal_mm: round1(number(sub.get(0x920a))),
    aperture: round1(number(sub.get(0x829d))),
    shutter: number(sub.get(0x829a)) ? formatShutter(number(sub.get(0x829a))) : '',
    iso: integer(sub.get(0x8827)),
  };
  for (const [k, v] of Object.entries(t)) if (v) out.technical[k] = v;
  out.takenAt = formatDate(text(sub.get(0x9003)), text(sub.get(0x9011)));
  return out;
}

/**
 * Copy of a JPEG without its metadata (EXIF, GPS, XMP, IPTC, color profile, comments); the image
 * itself is not touched. Some browsers write a few of these blocks in the images they produce.
 * With keepAdobe, the APP14 block stays: it says how the colors are coded, nothing about the photo.
 */
export function stripJPEG(bytes, keepAdobe = false) {
  const parts = [bytes.subarray(0, 2)];
  let complete = false;
  for (const s of segments(bytes)) {
    const metadata = (s.marker >= 0xe1 && s.marker <= 0xef && !(keepAdobe && s.marker === 0xee)) || s.marker === 0xfe;
    if (!metadata) parts.push(bytes.subarray(s.start, s.end));
    complete = s.marker === 0xda;
  }
  if (!complete) throw new Error('unreadable JPEG');
  const out = new Uint8Array(parts.reduce((n, p) => n + p.length, 0));
  let at = 0;
  for (const p of parts) { out.set(p, at); at += p.length; }
  return out;
}

/** True if the file is an upright sRGB JPEG: its pixels can go to the lab as they are. */
export function isPlainJPEG(bytes, orientation) {
  if (bytes[0] !== 0xff || bytes[1] !== 0xd8 || orientation > 1) return false;
  let sof = 0;
  for (const s of segments(bytes)) {
    if (s.marker >= 0xc0 && s.marker <= 0xcf && ![0xc4, 0xc8, 0xcc].includes(s.marker)) sof = bytes[s.start + 9];
    if (s.marker === 0xe2 && startsWith(bytes, s.start + 4, 'ICC_PROFILE\0')) {
      // The name of the profile, in ASCII or in UTF-16, names sRGB; any other one is converted.
      const name = new TextDecoder('latin1').decode(bytes.subarray(s.start, s.end)).replaceAll('\0', '');
      if (!/sRGB|61966/i.test(name)) return false;
    }
  }
  return sof === 1 || sof === 3;
}
