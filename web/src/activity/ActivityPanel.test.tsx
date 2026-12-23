import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { QueryClient } from '@tanstack/react-query';
import i18n from '../i18n/i18n';
import { PHONE_QUERY } from '../shell/breakpoints';
import { switchableMatchMedia } from '../test/mediaQuery';
import { APPROVAL, renderPanel, serve, snapshot, TASK, urlOf } from '../test/activityServer';

const mocks = vi.hoisted(() => ({
  isAdmin: true,
  requestGovernanceSection: vi.fn(),
}));

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: mocks.isAdmin }),
}));
vi.mock('../governance/sectionRequest', () => ({
  requestGovernanceSection: mocks.requestGovernanceSection,
}));

beforeEach(async () => {
  mocks.isAdmin = true;
  mocks.requestGovernanceSection.mockClear();
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('ActivityPanel', () => {
  const selected = () => screen.getByRole('tab', { selected: true }).textContent;

  // The queries are read before the panel opens, as the phone's bar has already counted them.
  const WAITING = {
    token: 'tok-1',
    conversation_id: 'conv-1',
    kind: 'input',
    question: 'Quale indirizzo?',
    priority: 0,
  };

  async function reopen(phone: boolean, approvals: (typeof WAITING)[]) {
    vi.stubGlobal('matchMedia', switchableMatchMedia(phone, PHONE_QUERY).matchMedia);
    serve(snapshot(), { approvals });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderPanel(vi.fn(), client);
    await screen.findByRole('heading', { name: 'Oggi' });
    await waitFor(() => {
      expect(client.isFetching()).toBe(0);
    });
    cleanup();
    renderPanel(vi.fn(), client);
    return client;
  }

  it('opens on Approvazioni on a phone when something waits, and stays there', async () => {
    const client = await reopen(true, [WAITING]);
    expect(selected()).toContain('Approvazioni');
    act(() => {
      client.setQueryData(['approvals'], []);
    });
    expect(selected()).toContain('Approvazioni');
  });

  it.each([
    ['a phone with nothing waiting', true, []],
    ['a desktop with something waiting', false, [WAITING]],
  ])('opens on Attività on %s', async (_, phone, approvals) => {
    await reopen(phone, approvals);
    expect(selected()).toContain('Attività');
  });

  it('shows the next tasks and the two days', async () => {
    serve(snapshot());
    renderPanel();
    expect(await screen.findByRole('heading', { name: 'Prossime' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Oggi' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Ieri' })).toBeInTheDocument();
    expect(screen.getByText('Pillola')).toBeInTheDocument();
    expect(screen.getByText('Tre notizie')).toBeInTheDocument();
  });

  it('says Niente for an empty day, and how many a capped day leaves out', async () => {
    serve(snapshot({}, { omitted: 3 }));
    renderPanel();
    expect(await screen.findByText('Niente')).toBeInTheDocument();
    expect(screen.getByText('Altre 3')).toBeInTheDocument();
  });

  it('labels a task awaiting its approval with the board label', async () => {
    serve(snapshot({ upcoming: [{ ...TASK, Status: 'pending_approval' }] }));
    renderPanel();
    expect(await screen.findByText('In attesa di approvazione')).toBeInTheDocument();
  });

  it('links a run to its chat, and leaves one without a chat as plain text', async () => {
    serve(snapshot());
    renderPanel();
    expect(await screen.findByRole('link', { name: 'Rassegna' })).toHaveAttribute(
      'href',
      '/c/conv-1',
    );
    expect(screen.getByText('Senza chat')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'Senza chat' })).toBeNull();
  });

  it('opens the scheduler board from "Vedi tutte le attività"', async () => {
    serve(snapshot());
    const onOpenBoard = renderPanel();
    fireEvent.click(await screen.findByRole('button', { name: 'Vedi tutte le attività' }));
    expect(mocks.requestGovernanceSection).toHaveBeenCalledWith('scheduler');
    expect(onOpenBoard).toHaveBeenCalledOnce();
  });

  it('offers no link to the board to someone who cannot open it', async () => {
    mocks.isAdmin = false;
    serve(snapshot());
    renderPanel();
    await screen.findByRole('heading', { name: 'Prossime' });
    expect(screen.queryByRole('button', { name: 'Vedi tutte le attività' })).toBeNull();
  });

  it('says so when the activity cannot be read', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('boom', { status: 502 }))),
    );
    renderPanel();
    expect(await screen.findByRole('alert')).toHaveTextContent('Impossibile caricare le attività.');
  });

  it('keeps the activity it has when a refresh fails', async () => {
    serve(snapshot());
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    renderPanel(vi.fn(), client);
    await screen.findByText('Tre notizie');
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('boom', { status: 502 }))),
    );
    await client.refetchQueries({ queryKey: ['activity'] });
    expect(client.getQueryState(['activity'])?.status).toBe('error');
    // React Query notifies its observers on the next macrotask: let the panel see the failure.
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(screen.getByText('Tre notizie')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('shows a mail alert and an outage among the runs, not among the approvals', async () => {
    serve(
      snapshot({
        days: [
          {
            date: '2026-12-20',
            rows: [
              {
                at: '2026-12-20T08:40:00Z',
                kind: 'mail_alert_down',
                id: 'mail-alert-down',
                cause: 'mail',
              },
              {
                at: '2026-12-20T08:00:00Z',
                kind: 'mail_alert',
                id: 'mail-alert-7',
                from: 'ada@example.com',
                subject: 'Contratto',
                notUseful: true,
              },
            ],
            omitted: 0,
            approvals: [],
            approvalsOmitted: 0,
          },
          { date: '2026-12-19', rows: [], omitted: 0, approvals: [], approvalsOmitted: 0 },
        ],
      }),
    );
    renderPanel();
    expect(
      await screen.findByText('ada@example.com — Contratto · segnato non utile'),
    ).toBeInTheDocument();
    expect(screen.getByText('Non riesco a leggere la posta dalle 09:40')).toBeInTheDocument();
    expect(screen.getAllByText('Avviso mail')).toHaveLength(2);
  });

  it('says the day of an outage that began before Ieri, in its line and its time', async () => {
    const outage = {
      at: '2026-12-17T08:40:00Z',
      kind: 'mail_alert_down' as const,
      id: 'mail-alert-down',
      cause: 'mail',
    };
    const empty = { omitted: 0, approvals: [], approvalsOmitted: 0 };
    serve(
      snapshot({
        days: [
          { date: '2026-12-20', rows: [], ...empty },
          { date: '2026-12-19', rows: [outage], ...empty },
        ],
      }),
    );
    renderPanel();
    expect(
      await screen.findByText('Non riesco a leggere la posta dalle 17 dic, 09:40'),
    ).toBeInTheDocument();
    expect(screen.getByText('17 dic, 09:40')).toBeInTheDocument();
    expect(screen.queryByText('09:40')).toBeNull();
  });

  it('puts a dot on Approvazioni while decisions wait', async () => {
    serve(snapshot(), {
      approvals: [
        { token: 't-1', conversation_id: 'conv-a', kind: 'approval', question: 'Ok?', priority: 0 },
      ],
      drafts: [
        {
          id: 'd-1',
          conversation_id: 'conv-b',
          status: 'pending',
          arguments: { recipient: 'marco@rossi.example' },
          expires_at: '2099-01-01T00:00:00Z',
        },
      ],
    });
    renderPanel();
    const tab = await screen.findByRole('tab', { name: /Approvazioni/ });
    expect(await within(tab).findByRole('img', { name: '2 da decidere' })).toBeInTheDocument();
  });

  it('has no dot on Approvazioni when nothing waits', async () => {
    const fetchMock = serve(snapshot());
    renderPanel();
    await screen.findByText('Tre notizie');
    await waitFor(() => {
      expect(fetchMock.mock.calls.map(([input]) => urlOf(input))).toEqual(
        expect.arrayContaining(['/api/approvals', '/api/message-drafts/pending']),
      );
    });
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    expect(screen.getByRole('tab', { name: 'Approvazioni' })).toBeInTheDocument();
    expect(screen.queryByRole('img', { name: /da decidere/ })).toBeNull();
  });

  it('opens on Attività, which shows no decided approval', async () => {
    serve(snapshot({}, { approvals: [APPROVAL] }));
    renderPanel();
    expect(
      await screen.findByRole('tab', { name: 'Attività', selected: true }),
    ).toBeInTheDocument();
    expect(screen.getByRole('tab', { name: 'Approvazioni' })).toBeInTheDocument();
    await screen.findByText('Tre notizie');
    expect(screen.queryByText(/Send a message/)).toBeNull();
    expect(screen.queryByRole('heading', { name: 'Autorizzazioni attive' })).toBeNull();
  });
});
