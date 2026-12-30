import { act, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

// A moment the CRM stamps (created_at, updated_at) as the reader lives it: in Rome, a little after
// midnight, when UTC still says yesterday.

/** 28 December 00:33:50 in Rome. */
const NOW = '2026-12-27T23:33:50Z';
const SAVED = '2026-12-27T23:33:24.000000Z';

beforeEach(async () => {
  vi.stubEnv('TZ', 'Europe/Rome');
  vi.useFakeTimers({ toFake: ['Date'], now: new Date(NOW) });
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
});

async function openMarco(): Promise<HTMLElement> {
  fireEvent.click(await screen.findByText('Marco Ferraris'));
  return screen.findByRole('complementary', { name: 'Marco Ferraris' });
}

/** The value beside a label in the panel's background list. */
async function fact(panel: HTMLElement, label: string): Promise<string> {
  const term = await within(panel).findByText(label, { selector: 'dt' });
  return term.nextElementSibling?.textContent ?? '';
}

describe('CRM moments', () => {
  it('runs on the clock of Rome', () => {
    expect(new Date().getTimezoneOffset()).toBe(-60);
    expect(new Date().getDate()).toBe(28);
  });

  it("shows the reader's own day for when a record was added", async () => {
    stubCRM({ personAt: SAVED });
    renderCRM();
    expect(await fact(await openMarco(), 'Aggiunto')).toBe('28 dic 2026');
  });

  it("shows the reader's own day for when a note was written", async () => {
    stubCRM({
      notes: [
        {
          id: 'n-1',
          attributes: {
            title: 'Chiamata di notte',
            created_at: SAVED,
            updated_at: SAVED,
            custom_fields: {},
          },
        },
      ],
    });
    renderCRM();
    const panel = await openMarco();
    expect(await within(panel).findByText('28 dic 2026')).toBeTruthy();
  });

  it("reads 'ora' for a record the server stamped a little ahead of the browser", async () => {
    stubCRM({ personAt: '2026-12-27T23:34:30.000000Z' });
    renderCRM();
    const name = await screen.findByText('Marco Ferraris');
    const row = name.closest<HTMLElement>('[role="row"]');
    if (row === null) throw new Error('no row');
    expect(within(row).getByText('ora')).toBeTruthy();
    expect(await fact(await openMarco(), 'Ultima attività')).toBe('ora');
  });
});
