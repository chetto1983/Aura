import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter, RouterProvider } from 'react-router';
import { AppShell } from '../AppShell';
import i18n from '../i18n/i18n';
import { fetchOnboardingStatus } from '../onboarding/onboardingApi';

vi.mock('../onboarding/onboardingApi', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../onboarding/onboardingApi')>();
  return {
    ...actual,
    fetchOnboardingStatus: vi.fn(),
  };
});

vi.mock('../onboarding/OnboardingWizard', () => ({
  default: ({ onClose }: { readonly onClose: () => void }) => (
    <div role="dialog" aria-label="Create identity">
      <button type="button" onClick={onClose}>
        Close
      </button>
    </div>
  ),
}));

vi.mock('../onboarding/FirstRunSetup', () => ({
  default: ({ onClose }: { readonly onClose: () => void }) => (
    <div role="dialog" aria-label="Set up profile">
      <button type="button" onClick={onClose}>
        Close
      </button>
    </div>
  ),
}));

vi.mock('../settings/SettingsWorkspace', () => ({
  default: ({ onCreateIdentity }: { readonly onCreateIdentity?: () => void }) => (
    <div>
      <div>Runtime settings</div>
      <button type="button" onClick={() => onCreateIdentity?.()}>
        Create identity
      </button>
    </div>
  ),
}));

vi.mock('../documents/DocumentsSurface', () => ({
  default: ({ mobileMenu }: { readonly mobileMenu?: ReactNode }) => (
    <section aria-label="Documents workspace">Document overview{mobileMenu}</section>
  ),
}));

// A page handed a menu button would show it, so these two show that they are handed none.
vi.mock('../crm/CRMWorkspace', () => ({
  default: ({ mobileMenu }: { readonly mobileMenu?: ReactNode }) => (
    <section aria-label="CRM workspace">{mobileMenu}</section>
  ),
}));

vi.mock('../board/BoardWorkspace', () => ({
  default: ({ mobileMenu }: { readonly mobileMenu?: ReactNode }) => (
    <section aria-label="Board workspace">{mobileMenu}</section>
  ),
}));

// The chat lane is a lazy chunk whose cold module graph (assistant-ui) took 20 s to load on
// WSL's /mnt/d. No test awaited that import, so it ran on into a later test and starved its
// timers (the readiness test timed out). These tests read the shell, never the chat lane,
// which the sibling AppShell suites stub the same way.
vi.mock('../chat/ExternalStoreChat', () => ({ ExternalStoreChat: () => null }));
vi.mock('../activity/ActivityPanel', () => import('@/test/activityPanelStub'));

vi.mock('../graph/GraphExplorer', () => ({
  default: () => <div data-testid="graph-workspace">Memory graph</div>,
}));

// The marketing-hero copy this operator console must NOT ship (ux-spec §350 / SC4).
const MARKETING_HERO_BLOCKLIST = [
  /get started for free/i,
  /sign up today/i,
  /trusted by/i,
  /supercharge/i,
  /unlock your/i,
  /the future of/i,
];

// AppShell mounts the header RuntimeStatusChip (polls /readyz), the conversation
// sidebar/search (GET /api/conversations), and the runtime footer, so the
// shell needs a QueryClient, a Router (useParams/useNavigate), and a stubbed fetch.
function renderShell() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <RouterProvider router={createMemoryRouter([{ path: '/*', element: <AppShell /> }])} />
    </QueryClientProvider>,
  );
}

// The shell beside a /login route, so a test can see where Sign out leads.
function renderShellWithLogin() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <RouterProvider
        router={createMemoryRouter([
          { path: '/', element: <AppShell /> },
          { path: '/login', element: <div>login page</div> },
        ])}
      />
    </QueryClientProvider>,
  );
}

// fetch for a shell whose provider is Authula: each POST to /auth/sign-out is recorded and
// gets `answer()`.
function stubAuthulaSignOut(answer: () => Response): RequestInit[] {
  const signOuts: RequestInit[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
      if (url === '/api/auth/config') {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              provider: 'authula',
              auth_base_path: '/auth',
              csrf_header_name: 'X-AUTHULA-CSRF-TOKEN',
              csrf_token: 'csrf-token',
            }),
            { status: 200, headers: { 'Content-Type': 'application/json' } },
          ),
        );
      }
      if (url === '/auth/sign-out') {
        signOuts.push(init ?? {});
        return Promise.resolve(answer());
      }
      if (url.includes('/api/conversations')) {
        return Promise.resolve(new Response('[]', { status: 200 }));
      }
      return Promise.resolve(new Response('{"ok":true,"ready":true,"deps":{}}', { status: 200 }));
    }),
  );
  return signOuts;
}

// The header button asks first; the question's own "Sign out" is the one that signs out.
function confirmSignOut(button: HTMLElement) {
  fireEvent.click(button);
  const question = screen.getByRole('dialog', { name: 'Sign out of Aura?' });
  fireEvent.click(within(question).getByRole('button', { name: 'Sign out' }));
}

describe('AppShell', () => {
  beforeEach(() => {
    localStorage.clear();
    vi.mocked(fetchOnboardingStatus).mockReset();
    vi.mocked(fetchOnboardingStatus).mockResolvedValue({
      required: false,
      completed: true,
      skipped: false,
      routeRequired: false,
    });
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url =
          typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
        // The signed-in operator is the seeded `local` admin, so the admin surfaces
        // (Settings/Governance) stay in the nav (MUSR-01 / D-03). It used to hold the '*'
        // wildcard; migration 0121 retired that repo-wide and plan 02-08 removed the client's
        // wildcard branch, so a fixture still handing out '*' now confers NOTHING and reads as
        // a non-admin. Spelled out as the six explicit names 0121 rewrote every wildcard row
        // into — the operator's real grants, not a shorthand for them.
        if (url.includes('/api/me')) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                identity_id: 'local',
                capabilities: [
                  'identity.create',
                  'identity.delete',
                  'agent.run',
                  'governance.read',
                  'governance.write',
                  'share.public',
                ],
              }),
              { status: 200 },
            ),
          );
        }
        // The conversation list / rot-events read as a JSON array; health as an object.
        if (url.includes('/api/conversations')) {
          return Promise.resolve(new Response('[]', { status: 200 }));
        }
        return Promise.resolve(new Response('{"ok":true,"ready":true,"deps":{}}', { status: 200 }));
      }),
    );
  });

  afterEach(async () => {
    vi.unstubAllGlobals();
    await i18n.changeLanguage('en');
  });

  it('renders the Aura brand mark', () => {
    const { container } = renderShell();
    expect(screen.getByRole('img', { name: /aura/i })).toBeTruthy();
    expect(container.firstElementChild?.className).toContain('aura-shell');
    expect(container.querySelector('.shell-header')).toBeTruthy();
    expect(container.querySelector('.shell-main')).toBeTruthy();
  });

  it('links the header to GitHub Discussions in a new tab', () => {
    renderShell();
    const link = screen.getByRole('link', { name: /GitHub Discussions/ });
    expect(link.getAttribute('href')).toBe('https://github.com/chetto1983/Aura/discussions');
    expect(link.getAttribute('target')).toBe('_blank');
    expect(link.getAttribute('rel')).toBe('noopener noreferrer');
  });

  it('shows the GitHub Discussions link only from the md breakpoint up', () => {
    renderShell();
    const link = screen.getByRole('link', { name: /GitHub Discussions/ });
    expect(link.classList.contains('hidden')).toBe(true);
    expect(link.classList.contains('md:inline-flex')).toBe(true);
  });

  it('exposes an accessible conversation rail resizer on the chat surface', () => {
    renderShell();

    expect(screen.getByRole('separator', { name: 'Resize conversation sidebar' })).toBeTruthy();
  });

  it('reserves a normal-flow controls row above the chat workspace', () => {
    const { container } = renderShell();
    const controls = container.querySelector('[data-chat-workspace-controls]');
    if (!(controls instanceof HTMLElement)) throw new Error('expected chat workspace controls');

    expect(controls.classList.contains('absolute')).toBe(false);
    expect(controls.classList.contains('shrink-0')).toBe(true);
    expect(controls.parentElement?.classList.contains('grid')).toBe(true);
    expect(controls.parentElement?.classList.contains('grid-rows-[auto_minmax(0,1fr)]')).toBe(true);
    expect(controls.nextElementSibling).not.toBeNull();
  });

  it('uses New chat as the sidebar primary action instead of identity creation', () => {
    renderShell();

    expect(screen.getByRole('button', { name: 'New chat' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Create identity' })).toBeNull();
  });

  it('switches the cockpit shell to Italian', async () => {
    renderShell();
    fireEvent.click(screen.getByRole('button', { name: 'Italiano' }));

    expect(screen.getByRole('navigation', { name: 'Principale' })).toBeTruthy();
    expect(screen.getAllByText('Documenti').length).toBeGreaterThan(0);
    // The left aside now hosts the conversation manager (replaced the placeholder
    // section labels); its heading is localised.
    expect(screen.getByText('Conversazioni')).toBeTruthy();
    expect(await screen.findByRole('status', { name: 'Stato runtime: Pronto' })).toBeTruthy();
  });

  it('ships no marketing-hero copy in the primary viewport', () => {
    const { container } = renderShell();
    const text = container.textContent ?? '';
    for (const pattern of MARKETING_HERO_BLOCKLIST) {
      expect(text).not.toMatch(pattern);
    }
  });

  it('mounts the runtime footer cluster (Tokens · Cache · Cost · Context)', () => {
    renderShell();
    expect(screen.getByText('Tokens')).toBeTruthy();
    expect(screen.getByText('Cache')).toBeTruthy();
    expect(screen.getByText('Cost')).toBeTruthy();
    // The Context label appears in both the footer caption and the gauge label.
    expect(screen.getAllByText('Context').length).toBeGreaterThan(0);
  });

  it('uses the header readiness status instead of a permanent runtime rail', async () => {
    const { container } = renderShell();

    expect(await screen.findByRole('status', { name: 'Runtime: Ready' })).toBeTruthy();
    expect(container.querySelector('#runtime-rail')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Open runtime status' })).toBeNull();
  });

  it('opens the onboarding wizard when first-run setup is still required', async () => {
    vi.mocked(fetchOnboardingStatus).mockResolvedValueOnce({
      required: true,
      completed: false,
      skipped: false,
      routeRequired: false,
    });

    renderShell();

    expect(await screen.findByRole('dialog', { name: 'Set up profile' })).toBeTruthy();
    expect(fetchOnboardingStatus).toHaveBeenCalledTimes(1);
  }, 15_000);

  it('opens the runtime settings workspace from the shell mode switcher', async () => {
    renderShell();

    // Settings is admin-gated and appears once /api/me resolves the operator's '*' grant.
    fireEvent.click(
      await within(screen.getByRole('navigation', { name: 'Primary' })).findByRole('button', {
        name: 'Settings',
      }),
    );

    await waitFor(() => {
      expect(screen.getByText('Runtime settings')).toBeTruthy();
    });
  });

  it('opens the identity wizard from the settings workspace action', async () => {
    renderShell();

    // Settings is admin-gated and appears once /api/me resolves the operator's '*' grant.
    fireEvent.click(
      await within(screen.getByRole('navigation', { name: 'Primary' })).findByRole('button', {
        name: 'Settings',
      }),
    );
    await screen.findByText('Runtime settings');
    fireEvent.click(screen.getByRole('button', { name: 'Create identity' }));

    expect(await screen.findByRole('dialog', { name: 'Create identity' })).toBeTruthy();
  });

  it('keeps Settings in the nav for a non-admin identity', async () => {
    // Settings' personal sections are every identity's (spec A1). That Governance is hidden
    // from a member once /api/me resolves is proven in AppShell.memberSettings.test.tsx, after
    // the member's rail has rendered.
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) => {
        const url =
          typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
        if (url.includes('/api/me')) {
          return Promise.resolve(
            new Response(JSON.stringify({ identity_id: 'u2', capabilities: ['agent.run'] }), {
              status: 200,
            }),
          );
        }
        if (url.includes('/api/conversations')) {
          return Promise.resolve(new Response('[]', { status: 200 }));
        }
        return Promise.resolve(new Response('{"ok":true,"ready":true,"deps":{}}', { status: 200 }));
      }),
    );
    renderShell();
    const nav = await screen.findByRole('navigation', { name: 'Primary' });
    expect(await within(nav).findByRole('button', { name: 'Settings' })).toBeTruthy();
    expect(within(nav).getByRole('button', { name: 'Chat' })).toBeTruthy();
  });

  it('opens the routed document workspace from the shell mode switcher', async () => {
    renderShell();

    fireEvent.click(
      within(screen.getByRole('navigation', { name: 'Primary' })).getByRole('button', {
        name: 'Documents',
      }),
    );

    await waitFor(() => {
      expect(screen.getByRole('region', { name: 'Documents' })).toBeTruthy();
    });
    expect(await screen.findByText('Document overview')).toBeTruthy();
    expect(screen.queryByTestId('footer-visible-metrics')).toBeNull();
  });

  it('keeps the conversation navigation scoped to the chat surface', async () => {
    const { container } = renderShell();

    expect(screen.getByText('Conversations')).toBeTruthy();

    fireEvent.click(
      within(screen.getByRole('navigation', { name: 'Primary' })).getByRole('button', {
        name: 'Graph',
      }),
    );

    await waitFor(() => {
      expect(screen.getByTestId('graph-workspace')).toBeTruthy();
    });
    expect(screen.queryByText('Conversations')).toBeNull();
    expect(screen.queryByPlaceholderText('Search conversations')).toBeNull();
    expect(screen.queryByRole('separator', { name: 'Resize conversation sidebar' })).toBeNull();
    expect(container.querySelector('.shell-side-nav')).toBeNull();
    expect(container.querySelector('main')?.className).toContain('lg:grid-cols-[minmax(0,1fr)]');
  });

  // The footer is the chat's token usage: it means nothing on another surface (operator,
  // 2026-12-11).
  it('shows the runtime footer only on the chat surface', async () => {
    renderShell();
    const primary = within(screen.getByRole('navigation', { name: 'Primary' }));

    expect(screen.getByTestId('footer-visible-metrics')).toBeTruthy();
    for (const away of ['Mail', 'Graph', 'Settings']) {
      fireEvent.click(await primary.findByRole('button', { name: away }));
      await waitFor(() => {
        expect(screen.queryByTestId('footer-visible-metrics')).toBeNull();
      });
      fireEvent.click(primary.getByRole('button', { name: 'Chat' }));
      expect(await screen.findByTestId('footer-visible-metrics')).toBeTruthy();
    }
  });

  it('keeps the one mail frame across trips to Chat, Graph and Documents and back', async () => {
    const { container } = renderShell();
    const primary = within(screen.getByRole('navigation', { name: 'Primary' }));
    const open = (name: string) => {
      fireEvent.click(primary.getByRole('button', { name }));
    };

    expect(container.querySelector('iframe')).toBeNull();
    open('Mail');
    const frame = await waitFor(() => {
      const shown = container.querySelector('iframe[title="Mail"]');
      expect(shown).not.toBeNull();
      return shown as HTMLIFrameElement;
    });
    // Documents moves the route to /documents/*: the frame must survive the route change too.
    for (const away of ['Chat', 'Graph', 'Documents']) {
      open(away);
      await waitFor(() => {
        expect(frame.closest('.hidden')).not.toBeNull();
      });
      open('Mail');
      await waitFor(() => {
        expect(frame.closest('.hidden')).toBeNull();
      });
      expect(container.querySelectorAll('iframe')).toHaveLength(1);
      expect(container.querySelector('iframe')).toBe(frame);
    }
  });

  it('opens the real Aura mobile sidebar from non-chat surfaces', async () => {
    renderShell();

    fireEvent.click(
      within(screen.getByRole('navigation', { name: 'Primary' })).getByRole('button', {
        name: 'Graph',
      }),
    );

    await waitFor(() => {
      expect(screen.getByTestId('graph-workspace')).toBeTruthy();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Open navigation' }));

    const drawer = screen.getByRole('dialog', { name: 'Aura' });
    const nav = within(drawer).getByRole('navigation', { name: 'Modes' });
    expect(within(nav).getByRole('button', { name: 'Chat' })).toBeTruthy();
    expect(within(nav).getByRole('button', { name: 'Documents' })).toBeTruthy();
    expect(within(nav).getByRole('button', { name: 'Settings' })).toBeTruthy();
    expect(within(drawer).queryByText('Projects')).toBeNull();
    expect(within(drawer).queryByText('Scheduled')).toBeNull();
  });

  // The Drawer is lg:hidden; a button shown above it opened nothing (the CRM, 2026-12-07).
  it('shows the Documents navigation button only where its drawer shows', async () => {
    renderShell();

    fireEvent.click(
      within(screen.getByRole('navigation', { name: 'Primary' })).getByRole('button', {
        name: 'Documents',
      }),
    );

    const documents = await screen.findByRole('region', { name: 'Documents workspace' });
    const button = within(documents).getByRole('button', { name: 'Open navigation' });
    expect(button.className.split(' ')).toContain('lg:hidden');
    fireEvent.click(button);
    const overlay = screen.getByRole('dialog', { name: 'Aura' }).parentElement;
    expect(overlay?.className.split(' ')).toContain('lg:hidden');
  });

  it.each(['Board', 'CRM'])('gives %s no menu button of its own', async (name) => {
    renderShell();

    fireEvent.click(
      within(screen.getByRole('navigation', { name: 'Primary' })).getByRole('button', { name }),
    );

    const page = await screen.findByRole('region', { name: `${name} workspace` });
    expect(within(page).queryByRole('button')).toBeNull();
  });

  it('has no page bar: the pages are in the header and in the drawer', () => {
    renderShell();

    expect(screen.queryByRole('navigation', { name: 'Modes' })).toBeNull();
  });

  it('does not fall back to the legacy passphrase logout route', async () => {
    const calls: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url =
          typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
        calls.push(`${init?.method ?? 'GET'} ${url}`);
        if (url === '/api/auth/config') {
          return Promise.resolve(new Response('auth unavailable', { status: 500 }));
        }
        if (url.includes('/api/conversations')) {
          return Promise.resolve(new Response('[]', { status: 200 }));
        }
        return Promise.resolve(new Response('{"ok":true,"ready":true,"deps":{}}', { status: 200 }));
      }),
    );
    renderShellWithLogin();

    const signOut = screen.getByRole('button', { name: 'Sign out' });
    expect(signOut.getAttribute('data-slot')).toBe('button');
    confirmSignOut(signOut);

    await waitFor(() => {
      expect(calls).toContain('GET /api/auth/config');
      expect(screen.queryByText('login page')).toBe(null);
    });
    expect(calls).not.toContain('POST /logout');
  });

  it('uses the Authula sign-out endpoint with its CSRF token when configured', async () => {
    const signOuts = stubAuthulaSignOut(
      () => new Response('{"message":"signed out"}', { status: 200 }),
    );
    renderShellWithLogin();

    confirmSignOut(screen.getByRole('button', { name: 'Sign out' }));

    await waitFor(() => {
      expect(signOuts[0]?.method).toBe('POST');
      expect(signOuts[0]?.credentials).toBe('same-origin');
      expect(signOuts[0]?.headers).toMatchObject({ 'X-AUTHULA-CSRF-TOKEN': 'csrf-token' });
      expect(screen.getByText('login page')).toBeTruthy();
    });
  });

  it('stays in the cockpit when the server does not end the session', async () => {
    const signOuts = stubAuthulaSignOut(
      () => new Response('{"message":"invalid csrf token"}', { status: 403 }),
    );
    renderShellWithLogin();
    const signOut = screen.getByRole('button', { name: 'Sign out' });

    confirmSignOut(signOut);

    await waitFor(() => {
      expect(signOuts).toHaveLength(1);
      expect(signOut.hasAttribute('disabled')).toBe(false);
    });
    expect(screen.queryByText('login page')).toBe(null);
  });

  it('goes to the login page when the server holds no session to end', async () => {
    stubAuthulaSignOut(() => new Response('{"message":"unauthorized"}', { status: 401 }));
    renderShellWithLogin();

    confirmSignOut(screen.getByRole('button', { name: 'Sign out' }));

    await waitFor(() => {
      expect(screen.getByText('login page')).toBeTruthy();
    });
  });
});
