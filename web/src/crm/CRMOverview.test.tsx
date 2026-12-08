import { act, fireEvent, screen, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
  vi.setSystemTime(new Date('2026-12-06T23:30:00Z'));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function openOverview() {
  stubCRM();
  renderCRM();
  await screen.findByText('Marco Ferraris');
  fireEvent.click(screen.getByRole('button', { name: 'Panoramica' }));
  return screen.findByRole('region', { name: 'Pipeline per fase' });
}

describe('CRMOverview', () => {
  it("shows the summary's counts and the pipeline in the board's stage order", async () => {
    const stages = await openOverview();
    expect(screen.getByText('Situazione: 6 dic 2026')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Contatti 9' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Aziende 6' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Trattative 5' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Valore della pipeline 501.000' })).toBeTruthy();
    const rows = within(stages).getAllByRole('row').slice(1);
    expect(rows.map((row) => row.textContent)).toEqual([
      'Prospezione00',
      'Negoziazione/Revisione4500.000',
      'Fase rinominata11.000',
    ]);
    // The stage's colour is the board's: the class its column wears.
    expect(rows[0]?.className).toContain('aura-option-green');
    expect(rows[1]?.className ?? '').not.toContain('aura-option');
  });

  it("counts the reader's own tasks by due day, and the team's as Relaticle does", async () => {
    await openOverview();
    const tasks = screen.getByRole('region', { name: 'Le mie attività in scadenza' });
    expect(await within(tasks).findByRole('button', { name: 'Scadute 1' })).toBeTruthy();
    expect(within(tasks).getByRole('button', { name: 'Oggi 1' })).toBeTruthy();
    expect(within(tasks).getByRole('button', { name: 'Prossimi 7 giorni 1' })).toBeTruthy();
    expect(
      within(tasks).getByText('Nel team, attività scadute: 3; in scadenza entro 7 giorni: 2.'),
    ).toBeTruthy();
    fireEvent.click(within(tasks).getByRole('button', { name: 'Scadute 1' }));
    expect(await screen.findByRole('region', { name: 'Scadute' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Le mie attività', current: 'page' })).toBeTruthy();
  });

  it('opens the list a count counts', async () => {
    await openOverview();
    fireEvent.click(screen.getByRole('button', { name: 'Aziende 6' }));
    expect(screen.getByRole('button', { name: 'Aziende', current: 'page' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Panoramica' }));
    fireEvent.click(await screen.findByRole('button', { name: 'Valore della pipeline 501.000' }));
    expect(screen.getByRole('button', { name: 'Trattative', current: 'page' })).toBeTruthy();
    expect(screen.getByRole('radio', { name: 'Pipeline', checked: true })).toBeTruthy();
  });
});
