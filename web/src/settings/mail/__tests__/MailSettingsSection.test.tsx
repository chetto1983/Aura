import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../../../i18n/i18n';
import { MailSettingsSection } from '../MailSettingsSection';

// MailSettingsSection: the identity's «Posta e calendario» pane in Settings. Accounts live in
// Posta, so the pane links there and holds, for an admin only, the provider OAuth apps every Google or Microsoft sign-in in Posta rides on.

let requested: string[] = [];

function renderSection(isAdmin: boolean) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <MailSettingsSection isAdmin={isAdmin} />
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
        return Promise.resolve(new Response(JSON.stringify({ providers: [] }), { status: 200 }));
      }),
    );
    await i18n.changeLanguage('it');
  });
  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('has no heading of its own and links to the accounts in Posta, nothing else for a member', () => {
    renderSection(false);
    expect(screen.queryByRole('heading')).toBeNull();
    expect(screen.queryByRole('button')).toBeNull();
    expect(requested).toEqual([]);
    const link = screen.getByRole('link', { name: 'Gestisci gli account in Posta' });
    expect(link.getAttribute('href')).toBe('/mail/settings/accounts');
    expect(link).toHaveAccessibleDescription('Gli account si aggiungono e si rimuovono in Posta.');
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
