import { readdirSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';
import { DESKTOP_QUERY, PHONE_QUERY } from '../breakpoints';

const read = (path: string) => readFileSync(resolve(process.cwd(), 'src', path), 'utf8');

describe('the shell’s breakpoints', () => {
  it('has one phone breakpoint, 48rem', () => {
    expect(PHONE_QUERY).toBe('(max-width: 47.999rem)');
    expect(DESKTOP_QUERY).toBe('(min-width: 64rem)');
  });

  it('cuts CSS at the same width as JavaScript', () => {
    const css = read('styles/responsive-containers.css');
    expect(css).toContain(`@media ${PHONE_QUERY} {`);
    // What is left at 44rem is the graph page's own container, not the shell's.
    expect(css.match(/[^\n]*44rem[^\n]*/g)).toEqual(['@container aura-graph (max-width: 44rem) {']);
  });

  it('cuts the card editor’s rules there too', () => {
    expect(read('board/board.css')).toContain(`@media ${PHONE_QUERY} {`);
  });

  it('writes no other media query in the shell', () => {
    const offenders = readdirSync(resolve(process.cwd(), 'src/shell'))
      .filter((file) => /\.tsx?$/.test(file) && !file.includes('.test.'))
      .filter((file) => file !== 'mediaQueries.ts')
      .filter((file) => /\(\s*(min|max)-(width|height)\s*:/.test(read(`shell/${file}`)));
    expect(offenders).toEqual([]);
  });
});
