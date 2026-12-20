# Site redesign around the 3D character, 2026 trends

Date: 2026-12-20. Owner: operator. Status: approved in chat ("vai", "rifa pure il sito seguendo i trend del 2026").

## Intent

The marketing site (GitHub Pages, branch `gh-pages`, IT/EN, light/dark) is what a buyer sees first. It gets the 3D plush Aura from the avatar spike (`D:\tmp\aura3d`, v2 loops; memory `project_avatar_3d_blender_spike`) and a 2026-grade look. The README and the cockpit follow, in this order (operator, 2026-12-20: "prima sito e README, poi il cockpit").

## Goals

- **Opening.** The opening carries the offer in three seconds:
  - a large headline;
  - a moving Aura-blue band behind it;
  - the 3D Aura disc in front of two real cockpit pieces, the morning digest and the approval card, cut from the existing real screenshots.
- **States.** A "Cosa sta facendo Aura" / "What Aura is doing" section shows the seven presence loops, each with the cockpit's own line ("Disponibile", "Aspetto la tua approvazione"…).
- **Type.** The cockpit's typefaces (Fraunces for titles, Atkinson Hyperlegible Next for text, both OFL, self-hosted) replace the system font, so site and product share one identity.
- **Link preview.** The og-image is redone with the 3D character.

## Non-goals

- The existing sections and copy stay. Only the opening is tightened, with the cro skill.
- The cockpit screenshots are not re-shot until the cockpit has the 3D character.
- Favicons and icons stay the A logo.

## Anti-goals

- **A mascot alone in the opening.** The 2026 trend is away from decorative illustration and toward real interface. The character speaks next to the real UI, never instead of it.
- **Copying Stripe's look.** From Stripe the site borrows a relationship: huge type, a live band, product UI layered at the right. It takes no colours, gradient art or layout measurements.
- **Weight or motion that costs the reader.**
  - Videos load only when visible, and each has a still poster.
  - Under reduced motion, only the posters show.
  - Nothing autoplays sound.

## Constraints

- **One HTML file.** The site is a single `index.html` with inline CSS at the root of `gh-pages`. `_tools/build-localized.cjs` (Playwright) generates `it/` and `en/` from it.
- **Format.** The loops ship in the spike's format: opaque H.264 MP4, 480×480, 4 s, cream backdrop `240,233,222`, cropped to a disc with CSS. Each is about 134–171 KB.
- **No invented claims.** Every claim on the page stays the one already written there.

## Approaches

| Approach | Trade-off |
|---|---|
| A. Site and README first, then the cockpit **(chosen)** | Fast visible result. For a few days the screenshots still show the 2D presence disc. |
| B. Cockpit first, then the site | Consistent screenshots from the start. The site waits days for the cockpit's lab VM run. |

## Design references

- **Stripe home.** The operator sent a screenshot of it as the reference.
- **SaaSFrame "10 SaaS landing page trends".** Real UI over illustration, motion with a purpose, expressive type.
- **Muse (muse.ai).** The character format, measured 2026-12-19: an opaque square MP4 in a CSS disc, with a two-layer crossfade.
- **Taste skill (`design-taste-frontend`).** Direction "viewport" with the signal subskill: a close view inside the tool, then pulling back to the whole task.

LibreChat and Hermes have no marketing site that bears on this, so neither applies.

## Left to the builder

- Exact sizes and breakpoints, and the band's colours, which come from Aura blue and the cream.
- Section rhythm and the motion timing.
- The verification: local Chrome in light and dark, desktop and phone, IT and EN, then the live Pages URL.
