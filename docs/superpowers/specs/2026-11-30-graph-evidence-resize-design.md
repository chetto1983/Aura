# Graph evidence pane resize design

## Intent

Make the Graph Explorer's lower selected-path pane adjustable on desktop, so an operator can give more space to the graph canvas or to the path/node list without changing the mobile composition.

## Goals

- Add a visible, keyboard-operable horizontal splitter above the lower selected-path pane on wide layouts.
- Keep the selected-path pane's height within usable bounds and remember the operator's choice per browser.
- Preserve the current mobile canvas-plus-capped-evidence layout.

## Non-goals

- Do not change graph data, PathStrip content, canvas rendering, or the existing filters-column behavior.
- Do not replace the Graph Explorer grid with a nested panel tree.

## Constraints

- Reuse the existing accessible sidebar-resize interaction: pointer drag, arrow-key changes, Shift steps, Home/End bounds, and localStorage persistence.
- Provide localized accessible names in English and Italian.
- Use Aura's existing semantic colors and desktop-only resize affordance.

## Approaches

1. CSS `resize`: small markup change, but no coherent keyboard control, bounds, or persistence.
2. Nested `react-resizable-panels`: supports vertical panels, but would replace the responsive CSS grid and risk remounting the canvas/mobile structure.
3. Generalize the existing sidebar resize primitive for a vertical axis: preserves the responsive grid, reuses the tested interaction contract, and adds only the required splitter. Chosen.

## Design

On `lg` and wider, the grid gains a one-pixel splitter row between the canvas and evidence rows. The lower pane defaults to 240px, can range from 144px to 480px, and stores its height as `aura.graph.evidenceHeight`. Dragging the splitter upward increases the pane; ArrowUp and ArrowDown offer the same directionality. The filters and inspector continue to span every desktop row. Below `lg`, the new splitter is hidden and the current capped evidence region remains unchanged.
