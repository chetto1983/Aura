import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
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

describe('CRMRecordHistory', () => {
  it("tells the agent's change from a click, and reads older pages on demand", async () => {
    const { urls } = stubCRM();
    renderCRM();
    fireEvent.click(await screen.findByText('Marco Ferraris'));
    const panel = await screen.findByRole('complementary', { name: 'Marco Ferraris' });
    const history = within(panel).getByRole('heading', { name: 'Cronologia' }).closest('section');
    if (history === null) throw new Error('no history section');
    const entries = await within(history).findAllByRole('listitem', {}, { timeout: 2000 });
    const changes = entries.filter((item) => item.parentElement?.tagName === 'OL');
    expect(changes.map((item) => item.textContent)).toEqual([
      expect.stringContaining('Telefono: 011 555 0101 → 011 555 0199'),
      expect.stringContaining('Nome: Marco Ferrari → Marco Ferraris'),
    ]);
    const [agentChange, clickChange] = changes;
    if (agentChange === undefined || clickChange === undefined) throw new Error('two entries');
    expect(within(agentChange).getByText('via Aura').title).toBe(
      "Fatta dall'agente di Aura per conto di Laura Bianchi",
    );
    expect(agentChange.textContent).toContain("l'ha modificato");
    expect(within(clickChange).queryByText('via Aura')).toBeNull();
    expect(clickChange.textContent).toContain("l'ha modificato");

    fireEvent.click(within(history).getByRole('button', { name: 'Modifiche precedenti' }));
    await waitFor(() => {
      expect(history.textContent).toContain("l'ha creato");
    });
    expect(history.textContent).toContain('Nome: vuoto → Marco Ferrari');
    expect(within(history).queryByRole('button', { name: 'Modifiche precedenti' })).toBeNull();
    expect(urls.filter((url) => url.startsWith('/api/crm/history/'))).toEqual([
      '/api/crm/history/people/p-1?page=1',
      '/api/crm/history/people/p-1?page=2',
    ]);
  });
});
