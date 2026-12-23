import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

const css = readFileSync(resolve(process.cwd(), 'src/styles/responsive-containers.css'), 'utf8');

describe('responsive shell containers', () => {
  it('leaves the Documents page’s safe area to the phone’s bar', () => {
    expect(css).toContain(".aura-shell[data-surface='documents'] .documents-library-header");
    expect(css).not.toContain('safe-area-inset-top');
    expect(css).not.toContain(".aura-shell[data-surface='documents'] .shell-bottom-dock");
  });

  it('takes the cost line off a touch screen with little height', () => {
    const short = css.slice(css.indexOf('@media (max-height: 34rem) and (pointer: coarse)'));
    expect(short.slice(0, short.indexOf('\n}'))).toContain('.shell-runtime-footer');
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
