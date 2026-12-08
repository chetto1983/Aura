import { act, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
});

async function search(text: string) {
  await screen.findByText('Marco Ferraris');
  fireEvent.click(screen.getByRole('button', { name: 'Cerca nel CRM' }));
  const dialog = await screen.findByRole('dialog', { name: 'Cerca nel CRM' });
  fireEvent.change(within(dialog).getByRole('searchbox', { name: 'Testo da cercare' }), {
    target: { value: text },
  });
  return dialog;
}

describe('CRMGlobalSearch', () => {
  it('groups the hits by type, says when there are more, and opens a contact', async () => {
    const { urls } = stubCRM();
    renderCRM();
    const dialog = await search('  Ferraris ');
    const people = await within(dialog).findByRole('region', { name: 'Contatti' });
    expect(within(dialog).getByRole('region', { name: 'Trattative' })).toBeTruthy();
    expect(within(dialog).getByRole('region', { name: 'Attività' })).toBeTruthy();
    expect(
      within(dialog).getByText('Alcuni tipi hanno altri risultati: precisa il testo.'),
    ).toBeTruthy();
    expect(urls).toContain('/api/crm/search?q=Ferraris');
    // The company under the name tells two people of one name apart (UI audit 2026-12-08, M5).
    fireEvent.click(
      within(people).getByRole('button', { name: 'Marco Ferraris Officine Meccaniche Ferraris' }),
    );
    expect(screen.queryByRole('dialog', { name: 'Cerca nel CRM' })).toBeNull();
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
  });

  it('opens a deal found from the contacts in the deals list', async () => {
    stubCRM();
    renderCRM();
    const dialog = await search('saldatura');
    const deals = await within(dialog).findByRole('region', { name: 'Trattative' });
    fireEvent.click(within(deals).getByRole('button', { name: 'Linea di saldatura robotizzata' }));
    expect(
      await screen.findByRole('complementary', { name: 'Linea di saldatura robotizzata' }),
    ).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Trattative', current: 'page' })).toBeTruthy();
  });

  it('opens the contact a task belongs to', async () => {
    const { urls } = stubCRM();
    renderCRM();
    const dialog = await search('Richiamare');
    const tasks = await within(dialog).findByRole('region', { name: 'Attività' });
    fireEvent.click(within(tasks).getByRole('button', { name: 'Richiamare Marco' }));
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
    expect(urls.some((url) => url.startsWith('/api/crm/tasks/t-1?'))).toBe(true);
  });

  it('says when a note belongs to no record, and when nothing matches', async () => {
    stubCRM();
    renderCRM();
    const dialog = await search('Chiamata');
    const notes = await within(dialog).findByRole('region', { name: 'Note' });
    fireEvent.click(within(notes).getByRole('button', { name: 'Chiamata con Marco' }));
    expect(
      await within(dialog).findByText(
        'Questo record non appartiene a nessun contatto, azienda o trattativa.',
      ),
    ).toBeTruthy();
    fireEvent.change(within(dialog).getByRole('searchbox', { name: 'Testo da cercare' }), {
      target: { value: 'Nessuno' },
    });
    expect(await within(dialog).findByText('Nessun risultato per "Nessuno".')).toBeTruthy();
  });
});
