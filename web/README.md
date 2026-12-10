# aura-web

The Aura operator cockpit frontend. A Vite 8 + React 19 + TypeScript 7 single package
whose production build is committed to `internal/webui/dist/` and embedded into the
single Go binary via `//go:embed all:dist`. `aura serve` serves the embedded shell.

## Scripts

| Script                  | What it does                                                                     |
| ----------------------- | -------------------------------------------------------------------------------- |
| `npm run dev`           | Vite dev server                                                                  |
| `npm run build`         | `generate-theme.mjs` → `tsc -b` → `vite build` into `../internal/webui/dist`     |
| `npm run lint`          | Oxlint with type information, `--max-warnings=0`                                 |
| `npm run lint:contract` | Eight positive/negative probes for typed rules, React, accessibility and imports |
| `npm run format:check`  | Prettier check                                                                   |
| `npm run typecheck`     | `tsc --noEmit`                                                                   |
| `npm run deadcode`      | Knip 6 checks unused dependencies, files and exports                             |
| `npm run test`          | Vitest + RTL (jsdom)                                                             |
| `npm run test:e2e`      | Playwright (boots `aura serve`)                                                  |

## Build output

`npm run build` writes to `../internal/webui/dist/` (NOT `web/dist/`). Go `//go:embed`
is package-relative and cannot reach `../web/dist`, so the committed embed source is
co-located with `internal/webui/embed.go`. Sourcemaps are disabled so the committed
bytes stay byte-stable across rebuilds. The ordinary `docker compose build aura`
builds the frontend once on Linux Node 24 and embeds it in the image. That build is
the validation authority; a separate `webbuild` export is unnecessary. The tracked
dist remains the input for host `go build` (PRD amendment #193 retired its freshness gate).

## Lint policy

`.oxlintrc.json` retains the migrated strict TypeScript checks, React and accessibility
rules. Import ordering and React Compiler config/gating use the supported JavaScript
plugin interface. The original React Compiler plugin also owns `set-state-in-effect`:
the native rule flags the existing asynchronous graph load, while the original rule
accepts it. No rule is removed to make that diagnostic disappear.
CI runs the contract probes sequentially: they briefly create source fixtures and
verify both rejected defects and accepted asynchronous effects before removing them.

Knip keeps the intentional `assistant-stream` pin and the dynamically imported
`read-excel-file/universal` dependency. Knip6 misclassifies the latter package without
a root export; XLSX renderer tests and the production import cover its actual use.

Stryker10's tsconfig preprocessor still calls the removed TypeScript JavaScript API
([upstream issue6111](https://github.com/stryker-mutator/stryker-js/issues/6111)).
Both Stryker configurations set `tsconfigFile` to an empty string to leave the copied
tsconfigs untouched. Every reference and include stays within this package, so sandbox
path rewriting is unnecessary. Revisit this setting if a config starts extending or
referencing files outside `web/`. Vitest still reads the copied tsconfigs; the separate
TypeScript7 typecheck and the mutation targets, thresholds and sandbox remain active.
Mutation testing runs in CI only, at the operator's request.

Vitest5 joins suite names with `>` when it matches a test filter. Stryker's Vitest runner
uses that separator from 10.1.1 on (it was a local patch of 10.0.0, the runtime
equivalent of [upstream PR6214](https://github.com/stryker-mutator/stryker-js/pull/6214));
the older space-separated filter executes zero tests and falsely labels covered mutants as
survivors. `npm run mutation:contract` verifies the runner's real helper against one
ordinary Vitest test, including the old filter's negative control. It executes no mutations.

Stryker runs the suites from a copy of `web/` in `.stryker-tmp/sandbox-*`, two levels
deeper, where a relative import of a repository fixture (`internal/...`) would point outside
the repository. `vitest.stryker.config.ts` resolves those imports from the repository root.
From 10.1 Stryker reports a test file that fails to load; 10.0 dropped it silently.

## Design tokens

`tokens/tokens.json` is the single hand-authored source for the dark-operator palette
and the `compact|operator|review` density tiers (default `operator`). `tokens/generate-theme.mjs`
(a tiny ~50-LOC generator, NOT Style Dictionary) emits `src/styles/theme.css` (the
Tailwind 4 `@theme` block + per-`data-density` override blocks). The theme-before-paint
script is INLINE+SYNCHRONOUS in `index.html` (it must run before first paint, so it is
hand-maintained there rather than bundled), keyed on `aura.theme` / `aura.density`
localStorage (shared with `src/theme/applyTheme.ts`). The generator asserts that the
inline script's keys/defaults still match `tokens.json $meta` and fails the build on
drift, so the single source stays authoritative. Regenerate after editing tokens:

```bash
node tokens/generate-theme.mjs
```

`src/styles/theme.css` is GENERATED — do not hand-edit.

## Brand & PWA icons

The mark is Ponte (`docs/superpowers/specs/2026-12-10-brand-ponte-design.md`). Its masters are
the SVGs in the repo-root `public/brand/`, built by VectorCraft 0.25.3 from the command lists in
`public/brand/src/` (`vectorcraft-cli run --commands src/<name>.steps.json --export <name>.svg`).
The cockpit draws the mark inline through `src/components/BrandMark.tsx`, whose two polygons are
copied from `aura-mark.svg` and `aura-mark-16.svg`.

`public/favicon.svg` is the 16-pixel cut on a 16 viewBox, in ink, or `#EEF2F6` under
`prefers-color-scheme: dark`. Keep it free of transforms, or 16 px stops landing on whole pixels.
The rest is rendered once and committed. After a change to the mark, run this from the repo root
(it needs `rsvg-convert` and Pillow):

```bash
for n in 16 32 48; do rsvg-convert -w $n -h $n public/brand/aura-mark-16.svg -o /tmp/fav-$n.png; done
python3 -c "from PIL import Image; i=[Image.open(f'/tmp/fav-{n}.png') for n in (16,32,48)]; i[2].save('web/public/favicon.ico', sizes=[(16,16),(32,32),(48,48)], append_images=i[:2])"
tile() {  # size, output, the mark's width as a share of the tile
  python3 - "$@" <<'PY'
import io, subprocess, sys
from PIL import Image
size, out, share = int(sys.argv[1]), sys.argv[2], float(sys.argv[3])
canvas = round(256 * share * size / 224)  # the mark is 224 wide on its 256 canvas
svg = open('public/brand/aura-mark.svg').read().replace('#172026', '#EEF2F6')
png = subprocess.run(['rsvg-convert', '-w', str(canvas), '-h', str(canvas)],
                     input=svg.encode(), capture_output=True, check=True).stdout
tile = Image.new('RGBA', (size, size), '#101214')
tile.alpha_composite(Image.open(io.BytesIO(png)), ((size - canvas) // 2, (size - canvas) // 2))
tile.convert('RGB').save(out)
PY
}
tile 180 web/public/apple-touch-icon.png 0.6
tile 192 web/public/pwa-192.png 0.6
tile 512 web/public/pwa-512.png 0.6
tile 512 web/public/pwa-maskable-512.png 0.56
```
