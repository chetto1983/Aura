"""Builds the site's media from the avatar spike's renders and the existing real screenshots.

Usage, from the site root:  python _tools/site-media.py <spike-dir> <cockpit-fonts-dir>
  spike-dir          D:/tmp/aura3d (renders/square_v2_mp4 and renders/square_v2_rgb/crema)
  cockpit-fonts-dir  D:/Aura/web/public/fonts

Writes assets/aura/<state>.mp4 + .webp poster, assets/ui/<card>-<theme>.webp crops at 1:1
(the screenshots are DPR 1: any downscale makes the 13 px UI text unreadable), and
assets/fonts/ with the OFL files.
"""
import shutil
import sys
from pathlib import Path

from PIL import Image

STATES = ["idle", "working", "awaiting-approval", "needs-input", "queued", "success", "error"]
# Boxes (left, top, right, bottom) on assets/hero-tight-{light,dark}.webp, 1000x545.
# The digest keeps the "Fonte ... 08:30" line, which the opening's callout 2 points at.
CARDS = {"digest": (0, 96, 640, 226), "approval": (12, 324, 470, 545)}
FONTS = ["fraunces-latin.woff2", "atkinson-hyperlegible-next-variable.woff2", "atkinson-hyperlegible-next-OFL.txt"]
FRAUNCES_COPYRIGHT = "Copyright 2018 The Fraunces Project Authors (https://github.com/undercasetype/Fraunces)"


def main(spike: Path, fonts: Path) -> None:
    site = Path(__file__).resolve().parent.parent
    aura, ui, out_fonts = site / "assets/aura", site / "assets/ui", site / "assets/fonts"
    for d in (aura, ui, out_fonts):
        d.mkdir(parents=True, exist_ok=True)

    for state in STATES:
        shutil.copyfile(spike / f"renders/square_v2_mp4/{state}.crema.mp4", aura / f"{state}.mp4")
        first = spike / f"renders/square_v2_rgb/crema/{state}/f_0000.png"
        Image.open(first).convert("RGB").save(aura / f"{state}.webp", quality=82, method=6)

    for theme in ("light", "dark"):
        shot = Image.open(site / f"assets/hero-tight-{theme}.webp").convert("RGB")
        for card, box in CARDS.items():
            shot.crop(box).save(ui / f"{card}-{theme}.webp", quality=90, method=6)

    for name in FONTS:
        shutil.copyfile(fonts / name, out_fonts / name)
    ofl = (fonts / "atkinson-hyperlegible-next-OFL.txt").read_text(encoding="utf-8").split("\n", 1)[1]
    (out_fonts / "fraunces-OFL.txt").write_text(FRAUNCES_COPYRIGHT + "\n" + ofl, encoding="utf-8")


if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]))
