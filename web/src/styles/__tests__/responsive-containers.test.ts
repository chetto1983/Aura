import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const css = readFileSync(resolve(process.cwd(), 'src/styles/responsive-containers.css'), 'utf8');

describe('responsive shell containers', () => {
  it('keeps the mobile Documents surface inside the shell with the bottom dock available', () => {
    expect(css).toContain(".aura-shell[data-surface='documents']");
    expect(css).toContain('grid-template-rows: minmax(0, 1fr) auto !important;');
    expect(css).toContain(".aura-shell[data-surface='documents'] .shell-header");
    expect(css).not.toContain(
      ".aura-shell[data-surface='documents'] .shell-header,\n  .aura-shell[data-surface='documents'] .shell-bottom-dock",
    );
    expect(css).not.toMatch(
      /\.aura-shell\[data-surface='documents'\]\s+\.shell-bottom-dock\s*\{\s*display:\s*none/i,
    );
  });

  it('takes the cost line off a phone, upright and on its side', () => {
    const upright = css.slice(css.indexOf('@container aura-shell (max-width: 44rem)'));
    const onItsSide = css.slice(css.indexOf('@media (max-height: 34rem) and (pointer: coarse)'));
    expect(upright.slice(0, upright.indexOf('\n}'))).toContain('.shell-runtime-footer');
    expect(onItsSide.slice(0, onItsSide.indexOf('\n}'))).toContain('.shell-runtime-footer');
  });

  it('brings the header back a moment after a field is left, so a tap still lands', () => {
    expect(css).toContain('max-height 0s 0.3s');
    expect(css).toMatch(/input:focus:not\(\s*\[type='checkbox'\]/);
  });

  it('measures the boot skeleton as it measures the shell', () => {
    expect(css).toMatch(/\.aura-shell,\s*\.aura-shell-skeleton\s*\{\s*container: aura-shell/);
  });

  it('keeps a field at 16px on a touch screen, against any class', () => {
    expect(css).toMatch(
      /@media \(pointer: coarse\) \{\s+:is\(input, textarea, select\):not\(#_\) \{\s+font-size: max\(1rem, 16px\);/,
    );
  });

  it('styles no page bar', () => {
    expect(css).not.toContain('shell-mode-tabbar');
  });

  it('keeps the mobile Graph canvas and evidence strip inside the shell row', () => {
    expect(css).toContain('@container aura-graph (max-width: 44rem)');
    expect(css).toContain('overflow: hidden !important;');
    expect(css).toContain('min-height: clamp(10rem, 34svh, 18rem) !important;');
    expect(css).toContain('min-height: 7rem !important;');
    expect(css).toContain('max-height: none !important;');
    expect(css).toContain('flex: 1 1 0% !important;');
  });
});
