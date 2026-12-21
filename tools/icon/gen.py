"""Builds the app icon from the banner pixel art (internal/banner/art.go).

Writes cmd/gta-radio-ripper/winres/icon.png (+ icon16.png), used by go-winres
to embed the Windows icon, and docs/icon.png for the README.
Needs Pillow:  python tools/icon/gen.py
"""
import pathlib
import re

from PIL import Image, ImageDraw

ROOT = pathlib.Path(__file__).resolve().parents[2]
src = (ROOT / "internal/banner/art.go").read_text(encoding="utf-8")
pal = {k: tuple(map(int, v.split(","))) for k, v in re.findall(r"'(\w)': \{(\d+, \d+, \d+)\}", src)}
rows = re.findall(r'^\t"([^"]+)",$', src, re.M)
H, W = len(rows), len(rows[0])
SPLIT_X, SPLIT_Y = 41, 11  # GTA | RADIO / RIPPER
BG = (24, 12, 38, 255)


def crop(x0, x1, y0=0, y1=H):
    ys = [y for y in range(y0, y1) if any(rows[y][x] in pal for x in range(x0, x1))]
    xs = [x for x in range(x0, x1) if any(rows[y][x] in pal for y in range(y0, y1))]
    return [[pal.get(rows[y][x]) for x in range(xs[0], xs[-1] + 1)] for y in range(ys[0], ys[-1] + 1)]


def art(n=48, gap=2):
    """GTA, RADIO and RIPPER stacked and centered on an n x n pixel grid."""
    parts = [crop(0, SPLIT_X), crop(SPLIT_X, W, 0, SPLIT_Y), crop(SPLIT_X, W, SPLIT_Y)]
    img = Image.new("RGBA", (n, n), (0, 0, 0, 0))
    y = (n - sum(len(p) for p in parts) - gap * (len(parts) - 1)) // 2
    for p in parts:
        ox = (n - len(p[0])) // 2
        for dy, r in enumerate(p):
            for dx, c in enumerate(r):
                if c:
                    img.putpixel((ox + dx, y + dy), c + (255,))
        y += len(p) + gap
    return img


def icon(size):
    base = Image.new("RGBA", (size, size), (0, 0, 0, 0))
    ImageDraw.Draw(base).rounded_rectangle((0, 0, size - 1, size - 1), size // 6, fill=BG)
    base.alpha_composite(art().resize((size, size), Image.NEAREST))
    return base


big = icon(512)
out = ROOT / "cmd/gta-radio-ripper/winres"
out.mkdir(parents=True, exist_ok=True)
big.resize((256, 256), Image.NEAREST).save(out / "icon.png")
big.resize((16, 16), Image.LANCZOS).save(out / "icon16.png")
big.resize((256, 256), Image.NEAREST).save(ROOT / "docs/icon.png")
print("ok")
