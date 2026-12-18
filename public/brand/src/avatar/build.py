"""Cut the 12 Aura avatar poses out of the magenta sheet with headless PhotoCraft.

One frame for every pose (poses.json `frame`), the feet of each on the same baseline, so
switching state never makes the figure jump. PhotoCraft keys the sheet and crops; libwebp
(Pillow) encodes, because PhotoCraft 0.24.6 writes a WebP's alpha chunk uncompressed
(202 KB of 217 KB on a 440x460 pose).

It also writes heads.json: per pose, the square around the face that the chat presence's disc
shows, centred on the eyes (the darkest opaque pixels in the head's band).

Usage: build.py <out dir>, with photocraft-cli on PATH. The sheet is sheet.webp beside this file.
"""

import json
import subprocess  # nosec B404
import sys
import tempfile
from pathlib import Path
from statistics import median_low

from PIL import Image

HERE = Path(__file__).parent
KEY = [  # magenta out, anywhere on the sheet, counters and gaps included
    ("select.magicWand", {"x": 3, "y": 3, "tolerance": 70, "contiguous": False, "antiAlias": True}),
    ("select.inverse", {}),
    (
        "select.refineEdge",
        {"smooth": 6, "feather": 0.5, "shiftEdge": -15, "decontaminate": True, "output": "layerMask"},
    ),
]
# The face square's side in pose pixels, and the band of rows the eyes can fall in.
HEAD = 270
EYE_ROWS = range(90, 360)


def photocraft(src, out, steps):
    flags = [arg for command, params in steps for arg in ("--cmd", command, "--params", json.dumps(params))]
    # Bandit's B603/B607 are silenced on purpose: a hand-run dev script Aura never ships or
    # runs, with a fixed program name, an argument list and no shell.
    result = subprocess.run(  # nosec B603 B607
        ["photocraft-cli", "run", str(src), *flags, "--out", str(out)],
        check=False,
        capture_output=True,
        text=True,
    )
    if result.returncode != 0:
        sys.exit(f"photocraft-cli failed on {out.name}:\n{result.stderr}")


def pose_steps(spec, frame):
    (x, y), (cx, cy, cw, ch) = spec["crop"], spec["cell"]
    steps = [
        ("image.crop", {"x": x, "y": y, "width": frame[0], "height": frame[1], "deleteCroppedPixels": False}),
        # Keep only this pose's own cell: a neighbour's hand can reach into the frame.
        ("select.rect", {"x": cx, "y": cy, "width": cw, "height": ch}),
        ("select.inverse", {}),
        ("edit.clear", {}),
    ]
    for rx, ry, rw, rh in spec.get("clear", []):
        steps += [("select.rect", {"x": rx, "y": ry, "width": rw, "height": rh}), ("edit.clear", {})]
    return steps


def head_square(name, image):
    """The square around the face: centred on the median of the opaque dark pixels in
    EYE_ROWS (the eyes, on this sheet) and set a little above them. It detects no eyes."""
    pixels = image.convert("RGBA").load()
    xs, ys = [], []
    for y in EYE_ROWS:
        for x in range(image.width):
            r, g, b, a = pixels[x, y]
            if a > 200 and r + g + b < 210:
                xs.append(x)
                ys.append(y)
    ex, ey = median_low(xs), median_low(ys)
    return {"pose": name, "x": ex - HEAD // 2, "y": ey - round(HEAD * 0.52), "size": HEAD}


def main():
    out = Path(sys.argv[1])
    cfg = json.loads((HERE / "poses.json").read_text())
    out.mkdir(parents=True, exist_ok=True)
    heads = []
    with tempfile.TemporaryDirectory() as tmp:
        keyed = Path(tmp) / "keyed.png"
        photocraft(HERE / "sheet.webp", keyed, KEY)
        for name, spec in cfg["poses"].items():
            png = Path(tmp) / f"{name}.png"
            photocraft(keyed, png, pose_steps(spec, cfg["frame"]))
            image = Image.open(png)
            image.save(out / f"{name}.webp", quality=82, alpha_quality=90, method=6)
            heads.append(head_square(name, image))
            print(name, (out / f"{name}.webp").stat().st_size, "bytes")
    (out / "heads.json").write_text(json.dumps(heads, indent=1) + "\n")


if __name__ == "__main__":
    main()
