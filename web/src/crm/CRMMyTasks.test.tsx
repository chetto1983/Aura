import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
  // 23:30 in UTC is already the 7th in Rome, Carla's zone: "today" is hers.
  vi.setSystemTime(new Date('2026-12-06T23:30:00Z'));
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function openMine() {
  renderCRM();
  await screen.findByText('Marco Ferraris');
  fireEvent.click(screen.getByRole('button', { name: 'Le mie attività' }));
}

describe('CRMMyTasks', () => {
  it("lists the reader's open tasks by due day in their own time zone", async () => {
    const { urls } = stubCRM();
    await openMine();
    const overdue = await screen.findByRole('region', { name: 'Scadute' });
    expect(within(overdue).getByRole('button', { name: 'Mandare il preventivo' })).toBeTruthy();
    const week = screen.getByRole('region', { name: 'Prossimi 7 giorni' });
    expect(within(week).getByRole('button', { name: 'Richiamare Marco' })).toBeTruthy();
    expect(within(week).getByText('11 dic 2026')).toBeTruthy();
    // The record a task belongs to, under its title (UI audit 2026-12-08, M7).
    expect(await within(week).findByText('Marco Ferraris')).toBeTruthy();
    const none = screen.getByRole('region', { name: 'Senza scadenza' });
    expect(within(none).getByRole('button', { name: 'Aggiornare il listino' })).toBeTruthy();
    const today = screen.getByRole('region', { name: 'Oggi' });
    expect(within(today).getByRole('button', { name: 'Confermare la consegna' })).toBeTruthy();
    const list = urls.find((url) => url.startsWith('/api/crm/tasks?')) ?? '';
    const params = new URL(list, 'http://x').searchParams;
    expect(JSON.parse(params.get('filter') ?? '')).toEqual({
      assigned_to_me: { $eq: true },
      custom_fields: { status: { $not_in: ['done'] } },
    });
    expect(params.get('sort')).toBe('due_date');
    // The entity's tools belong to its list, not here.
    expect(screen.queryByRole('button', { name: 'Esporta' })).toBeNull();
  });

  it('completes a task with the done status, and opens the record a task belongs to', async () => {
    const { sent } = stubCRM();
    await openMine();
    fireEvent.click(
      await screen.findByRole('checkbox', {
        name: 'Segna "Mandare il preventivo" come completata',
      }),
    );
    await waitFor(() => {
      expect(sent).toEqual([
        { method: 'PATCH', url: '/api/crm/tasks/t-2', body: { custom_fields: { status: 'done' } } },
      ]);
    });
    fireEvent.click(screen.getByRole('button', { name: 'Richiamare Marco' }));
    expect(await screen.findByRole('complementary', { name: 'Marco Ferraris' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Contatti', current: 'page' })).toBeTruthy();
  });

  it('says when nothing is assigned to the reader', async () => {
    stubCRM({ mine: [] });
    await openMine();
    expect(await screen.findByText('Nessuna attività aperta è assegnata a te.')).toBeTruthy();
  });

  it('assigns a new task to its writer, and an existing one as the CRM holds it', async () => {
    const { sent } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    fireEvent.click(await within(panel).findByRole('button', { name: "Aggiungi un'attività" }));
    const assignee = await within(panel).findByRole('combobox', { name: 'Assegnata a' });
    expect(assignee.textContent).toContain('carla@aura.test (tu)');
    fireEvent.change(within(panel).getByLabelText('Titolo'), { target: { value: 'Visita' } });
    fireEvent.click(within(panel).getByRole('button', { name: 'Salva' }));
    await waitFor(() => {
      expect(sent[0]).toEqual({
        method: 'POST',
        url: '/api/crm/tasks',
        body: { title: 'Visita', assignee_ids: ['u-me'], people_ids: ['p-1'] },
      });
    });
    fireEvent.click(await within(panel).findByRole('button', { name: 'Richiamare Marco' }));
    const held = await within(panel).findByRole('combobox', { name: 'Assegnata a' });
    await waitFor(() => {
      expect(held.textContent).toContain('bruno@aura.test');
    });
  });
});
