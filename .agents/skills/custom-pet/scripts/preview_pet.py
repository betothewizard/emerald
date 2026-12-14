#!/usr/bin/env python3
"""Render 1-4 candidate 32x32 emerald pet sprites into a Retina PNG preview.

Pure Python 3 standard library (no Pillow required). Each card displays:
- Top bar: candidate label (A/B/C/D) + ACTUAL 1:1 32x32px Retina Menu Bar icon
- Scene: emerald sunset landscape with the exact same 32x32 sprite rendered at
  3x3 logical blocks (6x6 Retina pixels = 96x96 on the 320x240 display)

Usage:
  python3 .agents/skills/custom-pet/scripts/preview_pet.py input.json output.png
"""

import json
import math
import struct
import sys
import zlib

FONT = {
    "A": ["01110", "10001", "10001", "11111", "10001", "10001", "10001"],
    "B": ["11110", "10001", "10001", "11110", "10001", "10001", "11110"],
    "C": ["01111", "10000", "10000", "10000", "10000", "10000", "01111"],
    "D": ["11110", "10001", "10001", "10001", "10001", "10001", "11110"],
    "1": ["00100", "01100", "00100", "00100", "00100", "00100", "01110"],
    "2": ["01110", "10001", "00001", "00110", "01000", "10000", "11111"],
    "3": ["11110", "00001", "00001", "01110", "00001", "00001", "11110"],
    "4": ["00010", "00110", "01010", "10010", "11111", "00010", "00010"],
}


def parse_hex(color: str) -> tuple[int, int, int]:
    c = color.strip().lstrip("#")
    if len(c) != 6:
        raise ValueError(f"Expected 6-digit hex color, got {color!r}")
    return int(c[0:2], 16), int(c[2:4], 16), int(c[4:6], 16)


def mix(a: tuple[int, int, int], b: tuple[int, int, int], t: float) -> tuple[int, int, int]:
    t = max(0.0, min(1.0, t))
    return (
        int(a[0] + (b[0] - a[0]) * t),
        int(a[1] + (b[1] - a[1]) * t),
        int(a[2] + (b[2] - a[2]) * t),
    )


def validate_option(label: str, grid: list[str], palette: dict[str, tuple[int, int, int]]) -> None:
    if len(grid) != 32:
        raise ValueError(f"Option {label!r}: expected 32 rows, got {len(grid)}")
    xs, ys = [], []
    for y, row in enumerate(grid):
        if len(row) != 32:
            raise ValueError(f"Option {label!r} row {y}: expected 32 cols, got {len(row)}")
        for x, ch in enumerate(row):
            if ch == ".":
                continue
            if ch not in palette:
                raise ValueError(f"Option {label!r} ({x},{y}): unknown palette char {ch!r}")
            xs.append(x)
            ys.append(y)
    if not xs:
        raise ValueError(f"Option {label!r}: sprite is completely empty")
    if min(xs) < 1 or max(xs) > 30 or min(ys) < 1 or max(ys) > 30:
        print(
            f"Warning: option {label!r} touches outer edge "
            f"(x={min(xs)}..{max(xs)}, y={min(ys)}..{max(ys)}); "
            f"recommended safe bounds are x=3..28, y=4..27.",
            file=sys.stderr,
        )


def render_card(
    label: str, grid: list[str], palette: dict[str, tuple[int, int, int]]
) -> tuple[int, int, list[bytes]]:
    w, h = 640, 436
    bar_h = 52
    buf = [[(0, 0, 0)] * w for _ in range(h)]

    # Simulated macOS dark Menu Bar
    for y in range(bar_h):
        for x in range(w):
            buf[y][x] = (0x1A, 0x1B, 0x26)
    for x in range(w):
        buf[bar_h - 1][x] = (0x34, 0x36, 0x4A)

    # Option label on top-left
    glyph = FONT.get(label[:1].upper())
    if glyph:
        for gy, row in enumerate(glyph):
            for gx, bit in enumerate(row):
                if bit == "1":
                    for dy in range(4):
                        for dx in range(4):
                            buf[12 + gy * 4 + dy][26 + gx * 4 + dx] = (0x89, 0xFF, 0xCA)

    # Highlighted Menu Bar pill with EXACT 1:1 32x32 Retina icon
    for y in range(6, 46):
        for x in range(546, 606):
            buf[y][x] = (0x2F, 0x32, 0x48)
    for sy in range(32):
        for sx in range(32):
            ch = grid[sy][sx]
            if ch in palette:
                buf[10 + sy][560 + sx] = palette[ch]

    # Emerald sunset landscape (320x192 scaled 2x -> 640x384)
    for x in range(320):
        u = (x - 160) / 160.0
        far = 95 + 16 * math.cos(x * 0.036) + 6 * math.sin(x * 0.1)
        near = 121 - 19 * u * u - 9 * math.sin(x * 0.056)
        ground = 139 - 5 * math.cos(x * 0.05)
        for sy in range(192):
            c = mix((0x21, 0x1E, 0x40), (0xA8, 0x6F, 0x93), (sy + 6) / 132.0)
            dx, dy = (x - 223) / 108.0, (sy - 104) / 40.0
            c = mix(c, (0xFF, 0xAD, 0x80), 0.78 * math.exp(-dx * dx - dy * dy))
            orb = max(0.0, min(1.0, (22.0 - math.hypot(x - 247.0, sy - 83.0)) / 5.0))
            c = mix(c, (0xFF, 0xDF, 0xA4), 0.70 * orb)
            c = mix(c, (0x49, 0x41, 0x6C), (sy - far) / 12.0)
            c = mix(c, (0x32, 0x32, 0x54), (sy - near) / 9.0)
            c = mix(c, (0x1B, 0x20, 0x3D), (sy - ground) / 17.0)
            c = mix(c, (0x21, 0x1B, 0x3A), u * u * 0.42)
            for dy2 in range(2):
                for dx2 in range(2):
                    buf[bar_h + sy * 2 + dy2][x * 2 + dx2] = c

    # Soft stars
    for i in range(9):
        sx, sy = 23 + (i * 73) % 276, 26 + (i * i * 3) % 52
        for dy in range(4):
            for dx in range(4):
                buf[bar_h + sy * 2 + dy][sx * 2 + dx] = (0xCB, 0xC0, 0xD8)

    # Ground shadow matching display/scene.cpp
    for y in range(bar_h + 308, bar_h + 320):
        for x in range(244, 396):
            buf[y][x] = (0x12, 0x22, 0x39)
    for y in range(bar_h + 320, bar_h + 328):
        for x in range(260, 380):
            buf[y][x] = (0x12, 0x22, 0x39)

    # Exact 32x32 sprite rendered at 6x6 Retina pixels (= 3x3 logical on 320x240)
    ox, oy, sc = 224, bar_h + 148, 6
    for sy in range(32):
        for sx in range(32):
            ch = grid[sy][sx]
            if ch in palette:
                col = palette[ch]
                for dy in range(sc):
                    for dx in range(sc):
                        buf[oy + sy * sc + dy][ox + sx * sc + dx] = col

    rows = []
    for y in range(h):
        row = bytearray()
        for x in range(w):
            row.extend(buf[y][x])
        rows.append(bytes(row))
    return w, h, rows


def write_png(path: str, w: int, h: int, rows: list[bytes]) -> None:
    raw = b"".join(b"\x00" + bytes(r) for r in rows)

    def chunk(tag: bytes, payload: bytes) -> bytes:
        return (
            struct.pack(">I", len(payload))
            + tag
            + payload
            + struct.pack(">I", zlib.crc32(tag + payload) & 0xFFFFFFFF)
        )

    ihdr = struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0)
    with open(path, "wb") as f:
        f.write(
            b"\x89PNG\r\n\x1a\n"
            + chunk(b"IHDR", ihdr)
            + chunk(b"IDAT", zlib.compress(raw, 9))
            + chunk(b"IEND", b"")
        )


def main() -> int:
    if len(sys.argv) != 3:
        print(f"Usage: {sys.argv[0]} <candidates.json> <output.png>", file=sys.stderr)
        return 2

    spec = json.load(open(sys.argv[1], "r", encoding="utf-8"))
    palette = {k: parse_hex(v) for k, v in spec["palette"].items()}
    options = spec["options"]
    if not (1 <= len(options) <= 4):
        raise ValueError(f"Expected 1 to 4 options, got {len(options)}")

    cards = []
    for idx, opt in enumerate(options):
        label = str(opt.get("label", chr(ord("A") + idx)))
        grid = opt["grid"]
        validate_option(label, grid, palette)
        cards.append(render_card(label, grid, palette))

    cw, ch = cards[0][0], cards[0][1]
    cols = 1 if len(cards) == 1 else 2
    rows_n = 1 if len(cards) <= 2 else 2
    gap = 16
    bg = bytes([0x10, 0x11, 0x1C])
    ow = cw * cols + gap * (cols + 1)
    oh = ch * rows_n + gap * (rows_n + 1)
    canvas = [bytearray(bg * ow) for _ in range(oh)]

    for i, (_, _, rows) in enumerate(cards):
        col = i % cols
        row = i // cols
        ox = gap + col * (cw + gap)
        oy = gap + row * (ch + gap)
        for y in range(ch):
            canvas[oy + y][ox * 3 : (ox + cw) * 3] = rows[y]

    write_png(sys.argv[2], ow, oh, canvas)
    print(f"Wrote {sys.argv[2]} ({ow}x{oh}, {len(cards)} option(s))")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
