"""Cut the 12 Aura avatar poses out of the magenta sheet with headless PhotoCraft.

One frame for every pose (poses.json `frame`), the feet of each on the same baseline, so
switching state never makes the figure jump. PhotoCraft keys the sheet and crops; libwebp
(Pillow) encodes, because PhotoCraft 0.24.6 writes a WebP's alpha chunk uncompressed
(202 KB of 217 KB on a 440x460 pose).

Usage: build.py <photocraft-cli> <sheet image> <out dir>
"""
import json
import subprocess
import sys
import tempfile
from pathlib import Path

from PIL import Image

HERE = Path(__file__).parent
KEY = [  # magenta out, anywhere on the sheet, counters and gaps included
    ("select.magicWand", {"x": 3, "y": 3, "tolerance": 70, "contiguous": False, "antiAlias": True}),
    ("select.inverse", {}),
    ("select.refineEdge", {"smooth": 6, "feather": 0.5, "shiftEdge": -15, "decontaminate": True,
                           "output": "layerMask"}),
]


def photocraft(cli, src, out, steps):
    args = [cli, "run", str(src)]
    for command, params in steps:
        args += ["--cmd", command, "--params", json.dumps(params)]
    result = subprocess.run(args + ["--out", str(out)], capture_output=True, text=True)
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


def main():
    cli, sheet, out = sys.argv[1], Path(sys.argv[2]), Path(sys.argv[3])
    cfg = json.loads((HERE / "poses.json").read_text())
    out.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory() as tmp:
        keyed = Path(tmp) / "keyed.png"
        photocraft(cli, sheet, keyed, KEY)
        for name, spec in cfg["poses"].items():
            png = Path(tmp) / f"{name}.png"
            photocraft(cli, keyed, png, pose_steps(spec, cfg["frame"]))
            Image.open(png).save(out / f"{name}.webp", quality=82, alpha_quality=90, method=6)
            print(name, (out / f"{name}.webp").stat().st_size, "bytes")


if __name__ == "__main__":
    main()
