# Aura's avatar poses

`sheet.webp` is the operator's 12-pose sheet on flat magenta (1424×1584, 2026-12-17). `build.py`
cuts it into one transparent WebP per pose, 440×460, feet on baseline y = 448, so a pose change
never makes the figure jump. `poses.json` holds the frame and each pose's crop and cell.
`heads.json` gives, per pose, the 270 px square around the face that the chat presence's 44 px
disc shows. `build.py` finds no eyes: it centres the square on the median of the opaque dark
pixels in rows 90–359, which on this sheet are the eyes and pupils, but which a redrawn pose
with dark hair or outlines in that band would pull off the face. Check the squares on a
rebuild.

```sh
PATH=<photocraft bin dir>:$PATH python3 -I build.py <out dir>
```

PhotoCraft 0.24.6 (headless `photocraft-cli`) keys out the magenta and crops; Pillow encodes the
WebP, because PhotoCraft writes the alpha chunk uncompressed. Rebuilt on 2026-12-17 from this
sheet, every pose came out byte-identical to the committed one.

The poses the cockpit renders, and `heads.json`, are copied into `web/src/chat/avatar/poses/`, which
holds only the poses a shipped surface uses. Rebuilt on 2026-12-18 with the head squares, the six
voice poses came out byte-identical again.
