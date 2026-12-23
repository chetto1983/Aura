import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../../i18n/i18n';
import { MailSettingsSection } from '../MailSettingsSection';

// MailSettingsSection: the identity's «Posta e calendario» pane in Settings. Accounts live in
// Posta, so the pane links there; it leads to the important-mail alerts, and holds, for an admin
// only, the provider OAuth apps every Google or Microsoft sign-in in Posta rides on.

let requested: string[] = [];
const openAlerts = vi.fn();

function renderSection(isAdmin: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <MailSettingsSection isAdmin={isAdmin} onOpenAlerts={openAlerts} />
    </QueryClientProvider>,
  );
}

describe('MailSettingsSection', () => {
  beforeEach(async () => {
    requested = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        requested.push(input instanceof Request ? input.url : String(input));
        return Promise.resolve(new Response(JSON.stringify({ providers: [] }), { status: 200 }));
      }),
    );
    await i18n.changeLanguage('it');
  });
  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('heads the pane, leads to the alerts and links to the accounts in Posta', () => {
    renderSection(false);
    expect(screen.getByRole('heading', { name: 'Posta e calendario' })).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Quali mail contano' }));
    expect(openAlerts).toHaveBeenCalledOnce();
    const link = screen.getByRole('link', { name: 'Gestisci gli account in Posta' });
    expect(link.getAttribute('href')).toBe('/MailClient/settings/accounts');
  });

  it('shows the provider apps to an admin', async () => {
    renderSection(true);
    expect(await screen.findByText(/App OAuth dei provider/)).toBeTruthy();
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
