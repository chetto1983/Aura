import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import i18n from '../i18n/i18n';
import { FOLLOW, renderPanel, serve, snapshot, urlOf } from '../test/activityServer';
import type { MailFollow } from './followsApi';
import { WaitingSection } from './WaitingSection';

const hoursAgo = (hours: number) => new Date(Date.now() - hours * 3_600_000).toISOString();

const OPEN: MailFollow = { ...FOLLOW, deadline: '2025-12-26T09:00:00Z' };
const ANSWERED: MailFollow = {
  ...FOLLOW,
  id: 43,
  state: 'answered',
  subject: 'Preventivo',
  changed_at: hoursAgo(71),
};
const UNDELIVERED: MailFollow = {
  ...FOLLOW,
  id: 44,
  state: 'undelivered',
  subject: 'Ordine',
  changed_at: hoursAgo(2),
  conversation_id: null,
};

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <WaitingSection timeZone="Europe/Rome" />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return client;
}

async function settle(fetchMock: ReturnType<typeof serve>) {
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalled();
  });
  await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
}

const titles = () =>
  screen.getAllByRole('listitem').map((row) => row.querySelector('a, span.min-w-0')?.textContent);

beforeEach(async () => {
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  cleanup();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

describe('WaitingSection', () => {
  it('lists the open ones by deadline, then the settled ones, newest first', async () => {
    serve(snapshot(), {
      follows: [
        ANSWERED,
        { ...OPEN, id: 45, subject: 'Dopo', deadline: '2025-12-29T09:00:00Z' },
        OPEN,
        UNDELIVERED,
        { ...FOLLOW, id: 46, state: 'expired', subject: 'Scaduta' },
        // Kept for the messages about them: the panel shows the last three days, and no stopped one.
        { ...ANSWERED, id: 47, subject: 'Vecchia', changed_at: hoursAgo(73) },
        { ...UNDELIVERED, id: 48, state: 'dropped', subject: 'Smessa' },
      ],
    });
    renderSection();
    expect(await screen.findByRole('heading', { name: 'Aura aspetta' })).toBeInTheDocument();
    expect(titles()).toEqual(['Offerta', 'Dopo', 'Ordine', 'Preventivo']);
    expect(screen.getByText('entro ven 26 dic · Marco Rossi')).toBeInTheDocument();
    expect(screen.getByText('ha risposto · Marco Rossi')).toBeInTheDocument();
    expect(screen.getByText('non consegnata · Marco Rossi')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Offerta' })).toHaveAttribute('href', '/c/conv-a');
    expect(screen.queryByRole('link', { name: 'Ordine' })).toBeNull();
    expect(
      screen.getByRole('button', { name: 'Non serve più: Offerta, Marco Rossi' }),
    ).toHaveTextContent('Non serve più');
    expect(
      screen.getByRole('button', { name: 'Continua a seguirla: Preventivo, Marco Rossi' }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole('button', { name: 'Continua a seguirla: Ordine, Marco Rossi' }),
    ).toBeInTheDocument();
    expect(screen.getAllByRole('button')).toHaveLength(4);
  });

  it('says the deadline in English', async () => {
    await i18n.changeLanguage('en');
    serve(snapshot(), { follows: [OPEN] });
    renderSection();
    expect(await screen.findByText('by Fri 26 Dec · Marco Rossi')).toBeInTheDocument();
  });

  it.each([
    [OPEN, /^Non serve più/, 'drop'],
    [ANSWERED, /^Continua a seguirla/, 'continue'],
  ])('posts a choice and drops the row the server moved', async (row, name, action) => {
    const fetchMock = serve(snapshot(), { follows: [row] });
    renderSection();
    fireEvent.click(await screen.findByRole('button', { name }));
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Aura aspetta' })).toBeNull();
    });
    const post = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST');
    expect(post && urlOf(post[0])).toBe(`/api/mail-follows/${String(row.id)}/answer`);
    expect(post?.[1]?.body).toBe(JSON.stringify({ action }));
  });

  it('keeps saying a row is gone after it left, until the next refresh', async () => {
    serve(snapshot(), { follows: [OPEN], answerStatus: 409 });
    const client = renderSection();
    fireEvent.click(await screen.findByRole('button', { name: /^Non serve più/ }));
    await waitFor(() => {
      expect(screen.queryByRole('link', { name: 'Offerta' })).toBeNull();
    });
    expect(screen.getByRole('alert')).toHaveTextContent('Nel frattempo è cambiato qualcosa');
    await act(() => new Promise((resolve) => setTimeout(resolve, 20)));
    await act(() => client.invalidateQueries({ queryKey: ['mail-follows'] }));
    await waitFor(() => {
      expect(screen.queryByRole('heading', { name: 'Aura aspetta' })).toBeNull();
    });
  });

  it.each([
    ['nothing is followed', {}],
    [
      'only an expired one waits, in Da decidere',
      { follows: [{ ...OPEN, state: 'expired' as const }] },
    ],
    ['the follow-ups are off', { followsStatus: 503 }],
  ])('is absent when %s', async (_why, served) => {
    const fetchMock = serve(snapshot(), served);
    renderSection();
    await settle(fetchMock);
    expect(screen.queryByRole('heading', { name: 'Aura aspetta' })).toBeNull();
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('sits in the Attività tab, while an expired one counts among the decisions', async () => {
    serve(snapshot(), { follows: [OPEN, { ...FOLLOW, id: 47, state: 'expired' }] });
    renderPanel();
    expect(await screen.findByRole('heading', { name: 'Aura aspetta' })).toBeInTheDocument();
    expect(await screen.findByText('1 decisione ti aspetta')).toBeInTheDocument();
  });

  it('says the follow-ups could not be read', async () => {
    serve(snapshot(), { followsStatus: 500 });
    renderSection();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Impossibile caricare le conversazioni seguite.',
    );
  });
});
