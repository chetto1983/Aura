# Aura's avatar poses

`sheet.webp` is the operator's 12-pose sheet on flat magenta (1424×1584, 2026-12-17). `build.py`
cuts it into one transparent WebP per pose, 440×460, feet on baseline y = 448, so a pose change
never makes the figure jump. `poses.json` holds the frame and each pose's crop and cell.

```sh
PATH=<photocraft bin dir>:$PATH python3 -I build.py <out dir>
```

PhotoCraft 0.24.6 (headless `photocraft-cli`) keys out the magenta and crops; Pillow encodes the
WebP, because PhotoCraft writes the alpha chunk uncompressed. Rebuilt on 2026-12-17 from this
sheet, every pose came out byte-identical to the committed one.

The poses the cockpit renders are copied into `web/src/chat/avatar/poses/`, which holds only the
poses a shipped surface uses.
