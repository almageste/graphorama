# Sample photos of the mockup: landscapes drawn by the program (no real photo).
# Usage: python3 photos.py <folder> [width, 2000 by default]
# The server reads each image again and re-encodes it without metadata before publishing it.
import numpy as np, sys, os
from PIL import Image, ImageFilter, ImageDraw, ImageFont
rng = np.random.default_rng(7)
OUT = sys.argv[1]
os.makedirs(OUT, exist_ok=True)

def noise1d(n, octaves=6, seed=0, rough=0.5):
    r = np.random.default_rng(seed); y = np.zeros(n); amp = 1.0; tot = 0
    for o in range(octaves):
        k = 2 ** (o + 1); pts = r.normal(size=k + 2)
        xs = np.linspace(0, k, n); y += amp * np.interp(xs, np.arange(k + 2), pts); tot += amp; amp *= rough
    return y / tot

def vgrad(h, w, top, bot, power=1.0):
    t = (np.linspace(0, 1, h) ** power)[:, None, None]
    top = np.array(top, float); bot = np.array(bot, float)
    return np.broadcast_to(top * (1 - t) + bot * t, (h, w, 3)).copy()

def mix(a, b, t): return a * (1 - t) + np.array(b, float) * t

def ridge_layer(img, base, amp, col, seed, haze_col=None, soft=0):
    h, w, _ = img.shape
    y = (base + amp * noise1d(w, 7, seed, 0.52)) * h
    rows = np.arange(h)[:, None]
    m = (rows > y[None, :]).astype(float)
    if soft:
        m = np.clip((rows - y[None, :]) / soft + 0.5, 0, 1)
    # slight gradient towards the bottom (mist at the foot)
    fade = np.clip((rows - y[None, :]) / (h * 0.25), 0, 1)
    c = np.array(col, float)
    if haze_col is not None:
        cc = mix(np.broadcast_to(c, (h, w, 3)), haze_col, (1 - fade)[..., None] * 0.0 + fade[..., None] * 0.35)
    else:
        cc = np.broadcast_to(c, (h, w, 3))
    img[:] = img * (1 - m[..., None]) + cc * m[..., None]

def sun(img, cx, cy, r, col, glow=0.4):
    h, w, _ = img.shape
    yy, xx = np.mgrid[0:h, 0:w]
    d = np.sqrt((xx - cx * w) ** 2 + (yy - cy * h) ** 2) / w
    g = np.exp(-(d / (r * 6)) ** 2) * glow + (d < r) * 0.9
    img[:] = mix(img, col, np.clip(g, 0, 1)[..., None])

def grain(img, s=6):
    img += rng.normal(0, s, img.shape[:2])[..., None]

def vignette(img, k=0.35):
    h, w, _ = img.shape
    yy, xx = np.mgrid[0:h, 0:w]
    d = ((xx / w - 0.5) ** 2 + (yy / h - 0.5) ** 2) * 2
    img *= (1 - k * d)[..., None]

def finish(img, name, bw=False):
    vignette(img); grain(img)
    a = np.clip(img, 0, 255).astype(np.uint8)
    im = Image.fromarray(a)
    if bw: im = im.convert("L").convert("RGB")
    W0 = im.width
    font = "/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf"
    f = ImageFont.truetype(font, int(W0 * 0.034)) if os.path.exists(font) else ImageFont.load_default(int(W0 * 0.034))
    txt = "© Lou Martin · graphorama"
    layer = Image.new("RGBA", im.size, (0, 0, 0, 0)); d = ImageDraw.Draw(layer)
    tw = d.textlength(txt, font=f); x = W0 - tw - W0 * 0.035; y = im.height - W0 * 0.035 - f.size
    d.text((x, y), txt, font=f, fill=(255, 255, 255, 92), stroke_width=max(1, int(W0 * 0.0012)), stroke_fill=(0, 0, 0, 38))
    im = Image.alpha_composite(im.convert("RGBA"), layer).convert("RGB")
    im.save(f"{OUT}/{name}.jpg", quality=82, optimize=True, progressive=True)

def trees(img, base, n, col, seed, hmin, hmax, wmax=10):
    h, w, _ = img.shape; r = np.random.default_rng(seed); im = Image.fromarray(np.zeros((h, w), np.uint8)); d = ImageDraw.Draw(im)
    for _ in range(n):
        x = r.uniform(0, w); th = r.uniform(hmin, hmax) * h; tw = r.uniform(2, wmax); yb = base * h + r.uniform(-5, 5)
        d.polygon([(x, yb - th), (x - th * 0.18, yb), (x + th * 0.18, yb)], fill=255)
        d.rectangle([x - tw / 2, yb - th * 0.2, x + tw / 2, yb + th * 0.08], fill=255)
    m = np.asarray(im, float)[..., None] / 255
    img[:] = img * (1 - m) + np.array(col, float) * m

W = int(sys.argv[2]) if len(sys.argv) > 2 else 2000
def mk(ar): return int(W / ar)

# 1 Blue ridges
h = mk(3/2); img = vgrad(h, W, (196, 206, 214), (236, 232, 224), 0.8)
for i, (b, c) in enumerate([(0.42, (150, 165, 180)), (0.52, (118, 134, 152)), (0.62, (86, 101, 121)), (0.74, (54, 64, 80)), (0.86, (28, 33, 43))]):
    ridge_layer(img, b, 0.10 - i * 0.012, c, 10 + i, (220, 222, 225))
finish(img, "cretes-bleues")
# 2 Dawn over the massif
h = mk(3/2); img = vgrad(h, W, (64, 70, 104), (238, 176, 130), 1.3); sun(img, 0.68, 0.55, 0.018, (255, 226, 180), 0.55)
for i, (b, c) in enumerate([(0.55, (150, 112, 120)), (0.64, (104, 78, 96)), (0.76, (60, 46, 62)), (0.88, (28, 22, 32))]):
    ridge_layer(img, b, 0.09, c, 30 + i)
finish(img, "aube-massif")
# 3 Winter horizon (long exposure)
h = mk(16/9); img = vgrad(h, W, (178, 186, 190), (214, 216, 212))
sea = vgrad(h, W, (120, 132, 140), (70, 80, 88)); m = (np.arange(h) > h * 0.56)[:, None, None]; img = np.where(m, sea, img)
sun(img, 0.3, 0.5, 0.003, (240, 240, 236), 0.35); finish(img, "horizon-hiver")
# 4 Jetty
h = mk(3/2); img = vgrad(h, W, (150, 160, 168), (205, 205, 200)); sea = vgrad(h, W, (112, 122, 130), (58, 66, 74)); img = np.where((np.arange(h) > h * 0.6)[:, None, None], sea, img)
d = Image.fromarray(np.zeros((h, W), np.uint8)); dd = ImageDraw.Draw(d)
dd.polygon([(0, h * 0.70), (W * 0.62, h * 0.598), (W * 0.62, h * 0.606), (0, h * 0.76)], fill=255)
for k in range(14):
    x = W * 0.62 * k / 13; y = h * 0.70 - (h * 0.10) * k / 13; dd.rectangle([x - 3, y, x + 3, y + h * 0.05 * (1 - k / 16)], fill=255)
mm = np.asarray(d, float)[..., None] / 255; img = img * (1 - mm) + np.array((24, 26, 30.)) * mm; finish(img, "jetee")
# 5 Lighthouse (vertical)
h = mk(2/3); img = vgrad(h, W, (60, 72, 92), (200, 170, 150), 1.2); sea = vgrad(h, W, (80, 86, 100), (30, 34, 44)); img = np.where((np.arange(h) > h * 0.72)[:, None, None], sea, img)
ridge_layer(img, 0.70, 0.02, (36, 38, 46), 50)
d = Image.fromarray(np.zeros((h, W), np.uint8)); dd = ImageDraw.Draw(d)
dd.polygon([(W * 0.56, h * 0.69), (W * 0.585, h * 0.42), (W * 0.615, h * 0.42), (W * 0.64, h * 0.69)], fill=255); dd.rectangle([W * 0.578, h * 0.385, W * 0.622, h * 0.425], fill=255)
mm = np.asarray(d, float)[..., None] / 255; img = img * (1 - mm) + np.array((30, 30, 36.)) * mm; sun(img, 0.6, 0.402, 0.004, (255, 236, 190), 0.25); finish(img, "phare")
# 6 Forest in the mist (vertical)
h = mk(4/5); img = vgrad(h, W, (206, 210, 204), (226, 226, 218))
for i, (c, n) in enumerate([((178, 184, 178), 40), ((140, 150, 142), 30), ((98, 108, 100), 22), ((52, 60, 54), 14)]):
    trees(img, 0.62 + i * 0.1, n, c, 60 + i, 0.25 + i * 0.07, 0.4 + i * 0.1, 6 + i * 4)
finish(img, "foret-brume")
# 7 Lone tree
h = mk(3/2); img = vgrad(h, W, (222, 222, 216), (236, 234, 226))
ridge_layer(img, 0.72, 0.015, (206, 204, 194), 70); trees(img, 0.74, 1, (40, 44, 40), 72, 0.28, 0.29, 10)
img[:, :] = img  # no change
finish(img, "arbre-seul", bw=True)
# 8 City night (bokeh)
h = mk(3/2); img = vgrad(h, W, (12, 14, 26), (30, 24, 34)); im = Image.fromarray(np.clip(img, 0, 255).astype(np.uint8)); d = ImageDraw.Draw(im, "RGBA"); r = np.random.default_rng(80)
for _ in range(90):
    x, y = r.uniform(0, W), r.uniform(h * 0.2, h * 0.95); s = r.uniform(10, 60); c = [(255, 170, 70), (215, 55, 43), (120, 170, 255), (255, 230, 180)][r.integers(0, 4)]
    d.ellipse([x - s, y - s, x + s, y + s], fill=c + (int(r.uniform(40, 120)),))
im = im.filter(ImageFilter.GaussianBlur(6)); img = np.asarray(im, float).copy()
img[int(h * 0.82):] *= 0.55; finish(img, "nuit-urbaine")
# 9 Wet street (vertical)
h = mk(2/3); img = vgrad(h, W, (20, 22, 30), (44, 40, 48)); im = Image.fromarray(np.clip(img, 0, 255).astype(np.uint8)); d = ImageDraw.Draw(im, "RGBA")
d.polygon([(W * 0.0, h), (W * 0.42, h * 0.45), (W * 0.58, h * 0.45), (W, h)], fill=(60, 56, 62, 255))
for k in range(6):
    y = h * 0.45 + k * 30; x = W * (0.2 + 0.11 * k); d.ellipse([x - 22, h * 0.3 - 22, x + 22, h * 0.3 + 22], fill=(255, 196, 120, 200)); d.rectangle([x - 4, h * 0.88 - 200, x + 4, h * 0.95], fill=(255, 190, 120, 60))
d.ellipse([W * 0.47, h * 0.62, W * 0.53, h * 0.80], fill=(10, 10, 14, 255)); d.ellipse([W * 0.482, h * 0.585, W * 0.518, h * 0.63], fill=(10, 10, 14, 255))
im = im.filter(ImageFilter.GaussianBlur(3)); img = np.asarray(im, float).copy(); finish(img, "rue-mouillee")
# 10 Dunes
h = mk(3/2); img = vgrad(h, W, (226, 208, 182), (244, 232, 214))
for i, (b, c) in enumerate([(0.40, (214, 176, 134)), (0.55, (196, 150, 104)), (0.72, (170, 120, 80)), (0.88, (130, 86, 56))]):
    ridge_layer(img, b, 0.06, c, 100 + i, soft=6)
finish(img, "dunes")
# 11 Mirror lake (square, black and white)
h = mk(1); img = vgrad(h, W, (170, 170, 170), (230, 230, 230)); ridge_layer(img, 0.40, 0.08, (60, 60, 60), 110); ridge_layer(img, 0.48, 0.02, (90, 90, 90), 111)
top = img[: h // 2].copy(); img[h // 2:] = top[::-1][: h - h // 2] * 0.82 + 20; finish(img, "lac-miroir", bw=True)
# 12 Snow field, small figure
h = mk(16/9); img = vgrad(h, W, (214, 222, 230), (246, 246, 244)); ridge_layer(img, 0.6, 0.03, (236, 238, 240), 120, soft=3)
im = Image.fromarray(np.clip(img, 0, 255).astype(np.uint8)); d = ImageDraw.Draw(im); d.rectangle([W * 0.7, h * 0.62, W * 0.703, h * 0.645], fill=(22, 22, 26)); d.ellipse([W * 0.6995, h * 0.607, W * 0.7035, h * 0.62], fill=(22, 22, 26)); d.rectangle([W * 0.6995, h * 0.622, W * 0.7035, h * 0.636], fill=(215, 55, 43))
img = np.asarray(im, float).copy(); finish(img, "neige")
# 13 Ridge, black and white (vertical)
h = mk(4/5); img = vgrad(h, W, (40, 40, 40), (200, 200, 200), 0.6)
for i, (b, c) in enumerate([(0.45, (120, 120, 120)), (0.6, (70, 70, 70)), (0.78, (20, 20, 20))]):
    ridge_layer(img, b, 0.16, c, 130 + i)
finish(img, "crete-nb", bw=True)
# 14 Rocks and sea
h = mk(3/2); img = vgrad(h, W, (190, 196, 200), (222, 222, 218)); sea = vgrad(h, W, (140, 152, 158), (90, 100, 108)); img = np.where((np.arange(h) > h * 0.5)[:, None, None], sea, img)
ridge_layer(img, 0.80, 0.12, (34, 36, 40), 140); finish(img, "rochers")

# The manifest (titles, series, tags, products, texts) goes with the images.
import shutil
shutil.copy(os.path.join(os.path.dirname(os.path.abspath(__file__)), "manifest.json"), OUT)
