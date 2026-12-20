import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import '../../i18n/i18n';
import { chooseOption, optionNames, shownOption } from '../../test/chooseOption';
import { ProfilePanel } from '../ProfilePanel';
import type { ProfileDoc } from '../profileApi';

// What matters here is the one thing onboarding could never do: change an answer, and remove
// one. Everything the panel writes rides the agent's always-block on every turn, so a veto
// that cannot be withdrawn is a rule the operator is stuck with.

function storedProfile(): ProfileDoc {
  return {
    name: 'Ada',
    role: 'programmatore',
    company: 'Aura',
    location: 'Example Town',
    timezone: 'Europe/Rome',
    lang: 'it',
    tonePreference: 'diretto',
    responseLength: 'breve',
    customInstructions: 'cita le fonti',
    defaultNotify: 'telegram',
    expertise: ['Go', 'Postgres'],
    stack: [],
    projects: [],
    goals: [],
    interests: [],
    people: [],
    vetoes: ['non scrivere email al mio posto'],
  };
}

function stubProfileFetch(initial: ProfileDoc | { readonly status: number }) {
  const put = vi.fn();
  vi.stubGlobal(
    'fetch',
    vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
      const method = (init?.method ?? 'GET').toUpperCase();
      if (method === 'PUT') {
        const body = JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as ProfileDoc;
        put(body);
        return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
      }
      if ('status' in initial) {
        return Promise.resolve(new Response('{}', { status: initial.status }));
      }
      return Promise.resolve(new Response(JSON.stringify(initial), { status: 200 }));
    }),
  );
  return put;
}

// sentProfile reads the body of a PUT, the first by default. The index access is guarded here
// once rather than asserted at every call site.
function sentProfile(put: ReturnType<typeof vi.fn>, index = 0): ProfileDoc {
  const call = put.mock.calls[index];
  if (call === undefined) throw new Error(`PUT ${String(index)} was not sent`);
  return call[0] as ProfileDoc;
}

describe('ProfilePanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('renders the stored profile so it can be revised', async () => {
    stubProfileFetch(storedProfile());
    render(<ProfilePanel />);

    expect(await screen.findByDisplayValue('Ada')).toBeTruthy();
    expect(screen.getByDisplayValue('Europe/Rome')).toBeTruthy();
    // The lists arrive as one comma-separated line each.
    expect(screen.getByDisplayValue('Go, Postgres')).toBeTruthy();
    expect(screen.getByDisplayValue('non scrivere email al mio posto')).toBeTruthy();
  });

  it('lets the operator stop the Aura animations at once, without saving the profile', async () => {
    stubProfileFetch(storedProfile());
    render(<ProfilePanel />);

    const animate = await screen.findByRole('switch', { name: 'Animate Aura' });
    expect(animate.getAttribute('aria-checked')).toBe('true');
    fireEvent.click(animate);
    expect(animate.getAttribute('aria-checked')).toBe('false');
    expect(localStorage.getItem('aura.animate')).toBe('off');
    localStorage.removeItem('aura.animate');
  });

  it('sends a cleared field as empty, so an answer can actually be removed', async () => {
    const put = stubProfileFetch(storedProfile());
    render(<ProfilePanel />);

    const company = await screen.findByDisplayValue('Aura');
    fireEvent.change(company, { target: { value: '' } });
    const vetoes = screen.getByDisplayValue('non scrivere email al mio posto');
    fireEvent.change(vetoes, { target: { value: '' } });

    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));

    await waitFor(() => {
      expect(put).toHaveBeenCalledTimes(1);
    });
    const sent = sentProfile(put);
    expect(sent.company).toBe('');
    expect(sent.vetoes).toEqual([]);
    expect(sent.name).toBe('Ada');
    expect(await screen.findByText('Profile saved.')).toBeTruthy();
  });

  it('splits a comma-separated list and drops the blanks', async () => {
    const put = stubProfileFetch(storedProfile());
    render(<ProfilePanel />);

    const expertise = await screen.findByDisplayValue('Go, Postgres');
    fireEvent.change(expertise, { target: { value: 'Go, , ArcadeDB ,' } });
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));

    await waitFor(() => {
      expect(put).toHaveBeenCalledTimes(1);
    });
    expect(sentProfile(put).expertise).toEqual(['Go', 'ArcadeDB']);
  });

  it.each([
    {
      field: 'expertise',
      stored: 'Go, Postgres',
      typed: 'Go, Postgres, ArcadeDB',
      want: ['Go', 'Postgres', 'ArcadeDB'],
    },
    {
      field: 'vetoes',
      stored: 'non scrivere email al mio posto',
      typed: 'non scrivere email al mio posto, niente spam',
      want: ['non scrivere email al mio posto', 'niente spam'],
    },
  ] as const)(
    'keeps a typed comma in $field so a second entry can follow',
    async ({ field, stored, typed, want }) => {
      const put = stubProfileFetch(storedProfile());
      render(<ProfilePanel />);

      const input = await screen.findByDisplayValue(stored);
      // One change event per keystroke: the moment the comma lands the list has an empty
      // tail, and re-rendering the parsed list on that keystroke deleted the comma before
      // the next entry could follow (measured 2026-09-10 on the appliance's settings page).
      fireEvent.change(input, { target: { value: `${stored},` } });
      expect((input as HTMLInputElement).value).toBe(`${stored},`);
      fireEvent.change(input, { target: { value: typed } });
      fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));

      await waitFor(() => {
        expect(put).toHaveBeenCalledTimes(1);
      });
      expect(sentProfile(put)[field]).toEqual(want);
    },
  );

  it('saves the default channel, and "Ask me every time" as empty', async () => {
    const put = stubProfileFetch(storedProfile());
    render(<ProfilePanel />);
    const label = 'Channel for reminders and scheduled results';

    await screen.findByDisplayValue('Ada');
    expect(shownOption(label)).toBe('Telegram');

    await chooseOption(label, 'Ask me every time');
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));
    await waitFor(() => {
      expect(put).toHaveBeenCalledTimes(1);
    });
    expect(sentProfile(put).defaultNotify).toBe('');

    await chooseOption(label, 'WhatsApp');
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));
    await waitFor(() => {
      expect(put).toHaveBeenCalledTimes(2);
    });
    expect(sentProfile(put, 1).defaultNotify).toBe('whatsapp');
  });

  // No Email: a mail later is the mail tool's send_at (plan 2026-12-14, decision 15).
  it('offers no email default channel', async () => {
    stubProfileFetch(storedProfile());
    render(<ProfilePanel />);

    await screen.findByDisplayValue('Ada');
    expect(await optionNames('Channel for reminders and scheduled results')).toEqual([
      'Ask me every time',
      'Telegram',
      'WhatsApp',
      'The conversation it was scheduled from',
      'No notification',
    ]);
  });

  it('offers a retry when the profile cannot be loaded', async () => {
    stubProfileFetch({ status: 502 });
    render(<ProfilePanel />);

    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy();
  });

  it('surfaces the server message when a save is refused', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
        if ((init?.method ?? 'GET').toUpperCase() === 'PUT') {
          return Promise.resolve(
            new Response(JSON.stringify({ error: 'profile: field too long' }), { status: 400 }),
          );
        }
        return Promise.resolve(new Response(JSON.stringify(storedProfile()), { status: 200 }));
      }),
    );
    render(<ProfilePanel />);

    fireEvent.click(await screen.findByRole('button', { name: 'Save profile' }));

    expect(await screen.findByText(/profile: field too long/)).toBeTruthy();
  });
});
