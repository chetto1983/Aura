"""Cut the chat presence's loop assets from the 3D spike's renders (one-off).

Usage: python scripts/cut-presence-posters.py <spike-dir> <out-dir>

  <spike-dir>  D:/tmp/aura3d/renders, holding square_v2_mp4/<state>.crema.mp4 and
               square_v2_rgb/crema/<state>/f_0000.png
  <out-dir>    web/src/chat/avatar/loops

Per state it copies the loop to <state>.mp4 and saves the composited frame 0 as
<state>.webp (480 px, quality 82, method 6), the same logic as the site's
_tools/site-media.py. The poster is what the disc shows before the loop plays.
Needs Pillow; no ffmpeg.
"""
import shutil
import sys
from pathlib import Path

from PIL import Image

STATES = ["idle", "working", "awaiting-approval", "needs-input", "queued", "success", "error"]
POSTER_PX = 480


def main(spike: Path, out: Path) -> None:
    out.mkdir(parents=True, exist_ok=True)
    for state in STATES:
        shutil.copyfile(spike / "square_v2_mp4" / f"{state}.crema.mp4", out / f"{state}.mp4")
        frame = Image.open(spike / "square_v2_rgb" / "crema" / state / "f_0000.png").convert("RGB")
        frame = frame.resize((POSTER_PX, POSTER_PX), Image.LANCZOS)
        frame.save(out / f"{state}.webp", "WEBP", quality=82, method=6)


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit(__doc__)
    main(Path(sys.argv[1]), Path(sys.argv[2]))
