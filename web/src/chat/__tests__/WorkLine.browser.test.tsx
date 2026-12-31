import { fireEvent, screen } from '@testing-library/react';
import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { end, liveRun, rows, setup, start, steps, lineButton } from './workHarness';

// A browser call on the work row is said in the card's words: no tool name, no session name and no
// whole address, which its server's title and its first argument would show (prd.md §12).

const OPEN = 'browser__agent_browser_open';
const SNAPSHOT = 'browser__agent_browser_snapshot';
const opened = '{"url":"https://it.wikipedia.org/wiki/Roma?x=1","session":"wikipedia"}';
const read = '{"session":"wikipedia"}';

beforeAll(async () => {
  await i18n.changeLanguage('it');
});
afterAll(async () => {
  await i18n.changeLanguage('en');
});
afterEach(() => {
  vi.unstubAllGlobals();
});

describe("a browser call's line", () => {
  it('says what Aura is doing, and on which site', () => {
    const run = liveRun();
    setup(
      run(
        ...start('a', OPEN, 1000, opened),
        ...end('a', 2000),
        ...start('b', SNAPSHOT, 3000, read),
      ),
    );
    expect(screen.getByTestId('work-current').textContent).toBe('Sta leggendo it.wikipedia.org');
  });

  it('says the finished steps in the form of the other tools', () => {
    const run = liveRun();
    setup(
      run(
        ...start('a', OPEN, 1000, opened),
        ...end('a', 2000),
        ...start('b', SNAPSHOT, 3000, read),
        ...end('b', 4000),
      ),
    );
    fireEvent.click(lineButton());
    const said = rows().map((row) => row.querySelector('button')?.textContent ?? '');
    expect(said[0]).toContain('Apertura di una pagina');
    expect(said[0]).toContain('it.wikipedia.org');
    expect(said[1]).toContain('Lettura di una pagina');
    expect(said[1]).toContain('it.wikipedia.org');
    for (const words of said)
      expect(words).not.toMatch(/https:|wiki\/Roma|agent_browser|Open page/);
    expect(steps().textContent).not.toMatch(/· wikipedia(?!\.org)/);
  });
});
