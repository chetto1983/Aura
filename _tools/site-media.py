"""Builds the site's avatar media and fonts from the avatar spike's renders and the cockpit.

Usage, from the site root:  python _tools/site-media.py <spike-dir> <cockpit-fonts-dir>
  spike-dir          D:/tmp/aura3d (renders/square_v2_mp4 and renders/square_v2_rgb/crema)
  cockpit-fonts-dir  D:/Aura/web/public/fonts

Writes assets/aura/<state>.mp4 + .webp poster and assets/fonts/ with the OFL files.
The screenshots and the assets/ui card crops are captured from a running cockpit at
2x (2026-12-25), not derived here.
"""
import shutil
import sys
from pathlib import Path

from PIL import Image

STATES = ["idle", "working", "awaiting-approval", "needs-input", "queued", "success", "error"]
FONTS = ["fraunces-latin.woff2", "fraunces-OFL.txt", "atkinson-hyperlegible-next-variable.woff2", "atkinson-hyperlegible-next-OFL.txt"]


def main(spike: Path, fonts: Path) -> None:
    site = Path(__file__).resolve().parent.parent
    aura, out_fonts = site / "assets/aura", site / "assets/fonts"
    for d in (aura, out_fonts):
        d.mkdir(parents=True, exist_ok=True)

    for state in STATES:
        shutil.copyfile(spike / f"renders/square_v2_mp4/{state}.crema.mp4", aura / f"{state}.mp4")
        first = spike / f"renders/square_v2_rgb/crema/{state}/f_0000.png"
        Image.open(first).convert("RGB").save(aura / f"{state}.webp", quality=82, method=6)

    for name in FONTS:
        shutil.copyfile(fonts / name, out_fonts / name)


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
