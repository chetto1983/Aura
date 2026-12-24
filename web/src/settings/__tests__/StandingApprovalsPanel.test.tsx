import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { StandingApprovalsPanel } from '../StandingApprovalsPanel';

// StandingApprovalsPanel holds the operator's grants and, below them, the tool policies. Under
// the dev and local_trusted profiles the gateway applies neither, and this suite pins the one
// sentence that says so: present when the server reports policies_enforced false, and absent
// in every other case (true, the field missing, /api/me failing or still loading), so a strict
// deployment never sees it flash.

const NOT_APPLIED = /saved but not applied/;
const GRANTS_NOT_APPLIED =
  /^On this profile \(server_production\) what you always approve is saved but not applied/;
const ME = { identity_id: 'local', capabilities: [] };

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

function answer(body: object, status = 200) {
  return () => new Response(JSON.stringify(body), { status });
}

// stubFetch answers the panel's reads: /api/me with `me`, or never when `me` is undefined, and
// an empty list for the grants, the policies and the policy form's tools.
function stubFetch(me?: () => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      if (urlOf(input) === '/api/me') {
        return me === undefined ? new Promise<Response>(() => undefined) : Promise.resolve(me());
      }
      return Promise.resolve(new Response('[]', { status: 200 }));
    }),
  );
}

function renderPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <StandingApprovalsPanel />
    </QueryClientProvider>,
  );
  return client;
}

afterEach(async () => {
  vi.unstubAllGlobals();
  await act(() => i18n.changeLanguage('en'));
});

describe('StandingApprovalsPanel', () => {
  it('is two cards, each with its empty sentence and what holds for it', async () => {
    stubFetch(answer(ME));
    renderPanel();
    const standing = screen.getByRole('region', { name: 'Always approved' });
    const rules = screen.getByRole('region', { name: 'Your rules' });
    await within(standing).findByText(/Nothing approved for good/);
    await within(rules).findByText(/No rules\./);
    expect(standing).toHaveTextContent('until you revoke them here');
    expect(rules).toHaveTextContent('A rule counts more than what you always approve');
    expect(screen.getAllByRole('heading').map((h) => h.textContent)).toEqual([
      'Always approved',
      'Your rules',
    ]);
  });

  // The words a person reads on this page name its two cards, and no profile, worker or policy.
  it.each(['en', 'it'])('speaks plainly in %s', async (language) => {
    await act(() => i18n.changeLanguage(language));
    stubFetch(answer(ME));
    renderPanel();
    await waitFor(() => {
      expect(screen.queryAllByTestId('spinner')).toEqual([]);
    });
    expect(document.body.textContent).not.toMatch(
      /profil|worker|task|standing|polic|approvazion[ei] permanent|sugli strumenti/i,
    );
  });

  it('breaks a long tool name anywhere and revokes it', async () => {
    const subject = 'server__a_tool_with_a_very_long_name_that_has_no_spaces';
    const sent: string[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        sent.push(`${init?.method ?? 'GET'} ${urlOf(input)}`);
        const list =
          urlOf(input) === '/api/approvals/grants'
            ? [{ tool: subject, action: '', subject, granted_at: '2026-10-09T18:00:00Z' }]
            : [];
        return Promise.resolve(new Response(JSON.stringify(list), { status: 200 }));
      }),
    );
    renderPanel();
    expect((await screen.findByText(subject)).className).toContain('wrap-anywhere');
    fireEvent.click(screen.getByRole('button', { name: 'Revoke' }));
    await waitFor(() => {
      expect(sent).toContain('POST /api/approvals/grants/revoke');
    });
  });

  it('says the policies and approvals are saved but not applied when the profile skips them', async () => {
    stubFetch(answer({ ...ME, policies_enforced: false }));
    renderPanel();
    const notice = await screen.findByText(NOT_APPLIED);
    expect(notice.closest('[role="status"]')).not.toBeNull();
  });

  it('says it in Italian too', async () => {
    await act(() => i18n.changeLanguage('it'));
    stubFetch(answer({ ...ME, policies_enforced: false }));
    renderPanel();
    expect(await screen.findByText(/sono salvati ma non applicati/)).toBeTruthy();
  });

  it.each([
    ['reports policies_enforced true', answer({ ...ME, policies_enforced: true })],
    ['omits the field, as an older daemon does', answer(ME)],
    ['fails', answer({ error: 'boom' }, 500)],
  ])('stays quiet when /api/me %s', async (_case, me) => {
    stubFetch(me);
    const client = renderPanel();
    await waitFor(() => {
      expect(client.getQueryState(['me'])?.status).not.toBe('pending');
    });
    await screen.findByText(/Nothing approved for good/);
    expect(screen.queryByText(NOT_APPLIED)).toBeNull();
  });

  // server_production applies the tool policies but refuses a gated call before any standing
  // approval is read (FW1b G-M9): only the approvals are said to be inert there.
  it('says only the standing approvals are not applied where policies apply but grants do not', async () => {
    stubFetch(answer({ ...ME, policies_enforced: true, grants_applied: false }));
    renderPanel();
    const notice = await screen.findByText(GRANTS_NOT_APPLIED);
    expect(notice.closest('[role="status"]')).not.toBeNull();
    expect(screen.queryByText(/“Your rules” and “Always approved”/)).toBeNull();
  });

  it('says that in Italian too', async () => {
    await act(() => i18n.changeLanguage('it'));
    stubFetch(answer({ ...ME, policies_enforced: true, grants_applied: false }));
    renderPanel();
    expect(
      await screen.findByText(/ciò che approvi per sempre è salvato ma non applicato/),
    ).toBeTruthy();
  });

  it.each([
    ['grants apply', answer({ ...ME, policies_enforced: true, grants_applied: true })],
    [
      'nothing applies, which the other notice says',
      answer({ ...ME, policies_enforced: false, grants_applied: false }),
    ],
  ])('keeps the approvals notice off when %s', async (_case, me) => {
    stubFetch(me);
    const client = renderPanel();
    await waitFor(() => {
      expect(client.getQueryState(['me'])?.status).not.toBe('pending');
    });
    await screen.findByText(/Nothing approved for good/);
    expect(screen.queryByText(GRANTS_NOT_APPLIED)).toBeNull();
  });

  it('does not show the notice while /api/me has not answered', async () => {
    stubFetch();
    renderPanel();
    await screen.findByText(/Nothing approved for good/);
    expect(screen.queryByText(NOT_APPLIED)).toBeNull();
  });
});
