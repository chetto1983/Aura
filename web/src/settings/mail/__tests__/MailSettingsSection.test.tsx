import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../../../i18n/i18n';
import { MailSettingsSection } from '../MailSettingsSection';

// MailSettingsSection: the identity's «Posta e calendario» pane in Settings. Accounts live in
// Posta, so the pane links there; it leads to the important-mail alerts, and holds, for an admin
// only, the provider OAuth apps every Google or Microsoft sign-in in Posta rides on.

let requested: string[] = [];
let alerts: unknown = { enabled: true, sentence: '', memory: false, documents: false };
const openAlerts = vi.fn();

function renderSection(isAdmin: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <MailSettingsSection isAdmin={isAdmin} onOpenAlerts={openAlerts} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

describe('MailSettingsSection', () => {
  beforeEach(async () => {
    requested = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url = input instanceof Request ? input.url : String(input);
        requested.push(url);
        const body = url === '/api/mail-alert' ? alerts : { providers: [] };
        return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
      }),
    );
    await i18n.changeLanguage('it');
  });
  afterEach(async () => {
    alerts = { enabled: true, sentence: '', memory: false, documents: false };
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('has no heading of its own, leads to the alerts and links to the accounts in Posta', () => {
    renderSection(false);
    expect(screen.queryByRole('heading')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Quali mail contano' }));
    expect(openAlerts).toHaveBeenCalledOnce();
    const link = screen.getByRole('link', { name: 'Gestisci gli account in Posta' });
    expect(link.getAttribute('href')).toBe('/mail/settings/accounts');
    expect(link).toHaveAccessibleDescription('Gli account si aggiungono e si rimuovono in Posta.');
  });

  it.each([
    [true, 'Avvisi attivi'],
    [false, 'Avvisi spenti'],
  ])('says on the row whether the alerts are on: %s', async (enabled, state) => {
    alerts = { enabled, sentence: '', memory: false, documents: false };
    renderSection(false);
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Quali mail contano' }),
      ).toHaveAccessibleDescription(state);
    });
  });

  it('keeps the row and says no state where there are no alerts to read', async () => {
    alerts = null;
    renderSection(false);
    await waitFor(() => {
      expect(requested).toContain('/api/mail-alert');
    });
    expect(screen.getByRole('button', { name: 'Quali mail contano' })).not.toHaveAttribute(
      'aria-describedby',
    );
  });

  it('shows the provider apps to an admin, inside the technical details', async () => {
    renderSection(true);
    const apps = await screen.findByText(/App OAuth dei provider/);
    const card = apps.closest('details');
    expect(card?.open).toBe(false);
    expect(card?.querySelector('summary')?.textContent).toContain('Dettagli tecnici');
    expect(requested).toContain('/api/mail/provider-apps');
  });

  it('hides the provider apps from a member, who never asks for them', () => {
    renderSection(false);
    expect(screen.queryByText(/App OAuth dei provider/)).toBeNull();
    expect(requested.filter((url) => url.includes('/api/mail/provider-apps'))).toEqual([]);
  });

  it('never calls the retired PIM routes', async () => {
    renderSection(true);
    await screen.findByText(/App OAuth dei provider/);
    expect(requested.filter((url) => url.includes('/api/connect/pim'))).toEqual([]);
  });
});
