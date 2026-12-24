"""Cut Aura's 3D loop assets from the Blender renders.

Usage: python scripts/cut-aura-loops.py <renders-dir> <set> <out-dir> <state> [<state> ...]

  <renders-dir>  D:/tmp/aura3d/renders, holding <set>_mp4/<state>.crema.mp4 and
                 <set>_rgb/crema/<state>/f_0000.png
  <set>          square_v2 for the presence's seven states, square_v3 for the voice's four
  <out-dir>      web/src/chat/avatar/loops

Per state it copies the loop to <state>.mp4 and saves the composited frame 0 as
<state>.webp (480 px, quality 82, method 6), the same logic as the site's
_tools/site-media.py. The poster is what the disc shows before the loop plays.
Needs Pillow; no ffmpeg.
"""
import shutil
import sys
from pathlib import Path

from PIL import Image

POSTER_PX = 480


def main(renders: Path, name: str, out: Path, states: list[str]) -> None:
    out.mkdir(parents=True, exist_ok=True)
    for state in states:
        shutil.copyfile(renders / f"{name}_mp4" / f"{state}.crema.mp4", out / f"{state}.mp4")
        frame = Image.open(renders / f"{name}_rgb" / "crema" / state / "f_0000.png").convert("RGB")
        frame = frame.resize((POSTER_PX, POSTER_PX), Image.LANCZOS)
        frame.save(out / f"{state}.webp", "WEBP", quality=82, method=6)


if __name__ == "__main__":
    if len(sys.argv) < 5:
        sys.exit(__doc__)
    main(Path(sys.argv[1]), sys.argv[2], Path(sys.argv[3]), sys.argv[4:])
