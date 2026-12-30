import { afterEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { InDataRouter } from '../../test/dataRouter';
import { ProfilePanel } from '../ProfilePanel';
import type { ProfileDoc } from '../profileApi';
import { PROFILE_KEY } from '../useProfile';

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
    voiceMode: true,
    expertise: ['Go', 'Postgres'],
    stack: [],
    projects: [],
    goals: [],
    interests: [],
    people: [],
    vetoes: ['non scrivere email al mio posto'],
  };
}

/** The server: `stored` is what it holds now, and a test changes it as another device would.
 * A refusal is Go's http.Error: the reason as plain text, naming no field. */
function serveProfile(initial: ProfileDoc = storedProfile()) {
  const server = {
    stored: initial,
    sent: [] as ProfileDoc[],
    readStatus: 200,
    refusal: '',
    /** While set, a save is answered only once it settles. */
    hold: undefined as Promise<void> | undefined,
  };
  vi.stubGlobal(
    'fetch',
    vi.fn(async (_input: RequestInfo | URL, init?: RequestInit) => {
      if ((init?.method ?? 'GET') !== 'PUT') {
        return new Response(JSON.stringify(server.stored), { status: server.readStatus });
      }
      const body = JSON.parse(init?.body as string) as ProfileDoc;
      server.sent.push(body);
      await server.hold;
      if (server.refusal !== '') {
        return new Response(`${server.refusal}\n`, {
          status: 400,
          headers: { 'Content-Type': 'text/plain; charset=utf-8' },
        });
      }
      server.stored = body;
      return new Response(JSON.stringify(body), { status: 200 });
    }),
  );
  return server;
}

function drawPanel() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <InDataRouter>
        <ProfilePanel />
      </InDataRouter>
    </QueryClientProvider>,
  );
  return client;
}

const field = (name: string) => screen.getByLabelText<HTMLInputElement>(name);
const type = (name: string, value: string) => {
  fireEvent.change(field(name), { target: { value } });
};
const save = () => {
  fireEvent.click(screen.getByRole('button', { name: 'Save profile' }));
};
const loaded = () => screen.findByDisplayValue('Ada');
const more = () => screen.getByText('More about you').closest('details');

async function sent(server: ReturnType<typeof serveProfile>): Promise<ProfileDoc> {
  await waitFor(() => {
    expect(server.sent).toHaveLength(1);
  });
  const [body] = server.sent;
  if (body === undefined) throw new Error('no PUT was sent');
  return body;
}

/** As another read of the same document would arrive: the list's row, or coming back. */
async function readAgain(client: QueryClient) {
  await act(async () => {
    await client.refetchQueries({ queryKey: PROFILE_KEY });
    // The query tells the form on a timer.
    await new Promise((told) => setTimeout(told, 10));
  });
}

/** Whether closing the tab now would be asked about. */
function holdsTheTab() {
  const close = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(close);
  return close.defaultPrevented;
}

const CARDS = {
  'Who you are': ['Name', 'Role', 'Company', 'Location', 'Time zone', 'Language'],
  'How Aura answers you': ['Tone', 'Response length', 'Custom instructions', 'Never do'],
};
const MORE = ['Expertise', 'Stack', 'Projects', 'Goals', 'Interests', 'People'];

describe('ProfilePanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('holds the stored profile in three cards, the third one closed', async () => {
    serveProfile();
    drawPanel();
    await loaded();

    for (const [card, names] of Object.entries(CARDS)) {
      const region = screen.getByRole('region', { name: card });
      for (const name of names) expect(within(region).getByLabelText(name)).toBe(field(name));
    }
    expect(more()?.open).toBe(false);
    for (const name of MORE) expect(more()).toContainElement(field(name));
    expect(field('Time zone').value).toBe('Europe/Rome');
    // The lists arrive as one comma-separated line each.
    expect(field('Expertise').value).toBe('Go, Postgres');
  });

  it('sends the sixteen fields as they are shown', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    const names = [...Object.values(CARDS).flat(), ...MORE];
    expect(names).toHaveLength(16);
    for (const name of names) type(name, `new ${name}`);
    save();

    expect(await sent(server)).toEqual({
      name: 'new Name',
      role: 'new Role',
      company: 'new Company',
      location: 'new Location',
      timezone: 'new Time zone',
      lang: 'new Language',
      tonePreference: 'new Tone',
      responseLength: 'new Response length',
      customInstructions: 'new Custom instructions',
      vetoes: ['new Never do'],
      expertise: ['new Expertise'],
      stack: ['new Stack'],
      projects: ['new Projects'],
      goals: ['new Goals'],
      interests: ['new Interests'],
      people: ['new People'],
      defaultNotify: 'telegram',
      voiceMode: true,
    });
    expect(await screen.findByText('Profile saved.')).toBeTruthy();
  });

  it('keeps the channel chosen elsewhere after the form was opened', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    type('Name', 'Bea');
    server.stored = { ...server.stored, defaultNotify: 'whatsapp', voiceMode: false };
    save();
    const body = await sent(server);
    expect(body.defaultNotify).toBe('whatsapp');
    expect(body.voiceMode).toBe(false);
    expect(body.name).toBe('Bea');
  });

  it('sends a cleared field as empty, so an answer can actually be removed', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    type('Company', '');
    type('Never do', '');
    save();
    const body = await sent(server);
    expect(body.company).toBe('');
    expect(body.vetoes).toEqual([]);
  });

  it('says how to write more than one company, and keeps the line as it was written', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    expect(field('Company')).toHaveAccessibleDescription(
      'If your papers are made out to more than one company, write them all, separated by commas.',
    );
    const both = 'Falegnameria Brentasole S.r.l., Impianti Sorgente S.p.A.';
    type('Company', both);
    save();
    expect((await sent(server)).company).toBe(both);
    expect(await screen.findByText('Profile saved.')).toBeTruthy();
    expect(field('Company').value).toBe(both);
  });

  it('keeps a comma as it is typed, and splits on save', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    type('Expertise', 'Go, ');
    expect(field('Expertise').value).toBe('Go, ');
    type('Expertise', 'Go, , ArcadeDB ,');
    save();
    expect((await sent(server)).expertise).toEqual(['Go', 'ArcadeDB']);
  });

  it('leaves a list nobody touched as the server holds it, commas and all', async () => {
    const server = serveProfile({ ...storedProfile(), people: ['Rossi, Mario'] });
    drawPanel();
    await loaded();
    type('Name', 'Bea');
    save();
    expect((await sent(server)).people).toEqual(['Rossi, Mario']);
  });

  it('keeps what is being typed when the document is read again, and takes in the rest', async () => {
    const server = serveProfile();
    const client = drawPanel();
    await loaded();
    type('Expertise', 'Go, Postgres, SQL, ');
    server.stored = { ...server.stored, expertise: ['Rust'], role: 'architetto' };
    await readAgain(client);
    await waitFor(() => {
      expect(field('Role').value).toBe('architetto');
    });
    expect(field('Expertise').value).toBe('Go, Postgres, SQL, ');
  });

  it('follows the server again in a field typed back to what it said', async () => {
    const server = serveProfile();
    const client = drawPanel();
    await loaded();
    type('Name', 'Ad');
    expect(holdsTheTab()).toBe(true);
    type('Name', 'Ada');
    server.stored = { ...server.stored, name: 'Bea' };
    await readAgain(client);
    await waitFor(() => {
      expect(field('Name').value).toBe('Bea');
    });
    expect(holdsTheTab()).toBe(false);
  });

  it('keeps the form when a later read fails', async () => {
    const server = serveProfile();
    const client = drawPanel();
    await loaded();
    type('Name', 'Bea');
    server.readStatus = 502;
    await readAgain(client);
    expect(field('Name').value).toBe('Bea');
  });

  it('keeps what is typed while a save is on its way', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    let release: () => void = () => undefined;
    server.hold = new Promise((resolve) => {
      release = resolve;
    });
    type('Name', 'Bea');
    type('Role', 'capo');
    save();
    await sent(server);
    expect(screen.getByRole('button', { name: 'Save profile' })).toBeDisabled();
    type('Role', 'capo reparto');
    await act(async () => {
      release();
      await server.hold;
    });
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save profile' })).toBeEnabled();
    });
    expect(field('Role').value).toBe('capo reparto');
    expect(field('Name').value).toBe('Bea');
    expect(screen.queryByText('Profile saved.')).toBeNull();
  });

  it.each([
    ['Interests', 'x'.repeat(257), 'Interests: one entry is too long, the limit is 256'],
    // 129 two-byte letters: the server counts bytes.
    ['People', 'è'.repeat(129), 'People: one entry is too long, the limit is 256'],
    [
      'Goals',
      Array.from({ length: 33 }, (_, i) => `g${String(i)}`).join(),
      'Goals: at most 32 entries',
    ],
  ])('opens the closed card on the field the server refuses: %s', async (name, value, why) => {
    const server = serveProfile();
    server.refusal = 'profile: list entry too long';
    drawPanel();
    await loaded();
    type(name, value);
    save();
    await waitFor(() => {
      expect(field(name)).toHaveFocus();
    });
    expect(more()?.open).toBe(true);
    expect(field(name)).toHaveAttribute('aria-invalid', 'true');
    expect(field(name)).toHaveAccessibleDescription(new RegExp(why));
    // The server's English stays out of the person's sentence, and nothing else is said.
    expect(screen.queryByText(/profile:/)).toBeNull();
    expect(screen.getAllByRole('alert')).toHaveLength(1);
    expect(field(name).value).toBe(value);
    type(name, 'short');
    expect(field(name)).not.toHaveAttribute('aria-invalid');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('goes to a refused field of an open card, and leaves the third one closed', async () => {
    const server = serveProfile();
    server.refusal = 'profile: custom instructions too long';
    drawPanel();
    await loaded();
    type('Custom instructions', 'x'.repeat(2001));
    save();
    await waitFor(() => {
      expect(field('Custom instructions')).toHaveFocus();
    });
    expect(field('Custom instructions')).toHaveAccessibleDescription(
      /Custom instructions is too long, the limit is 2000/,
    );
    expect(more()?.open).toBe(false);
  });

  it('says a refusal it does not know in a plain sentence', async () => {
    const server = serveProfile();
    server.refusal = 'invalid request body';
    drawPanel();
    await loaded();
    type('Name', 'Bea');
    save();
    expect(await screen.findByRole('alert')).toHaveTextContent(
      "Couldn't save. Your changes are still here: try again.",
    );
    expect(screen.queryByText(/invalid request body/)).toBeNull();
  });

  it('stops asking to try again once the edits are undone', async () => {
    const server = serveProfile();
    server.refusal = 'invalid request body';
    drawPanel();
    await loaded();
    type('Name', 'Bea');
    save();
    await screen.findByRole('alert');
    type('Name', 'Ada');
    expect(screen.queryByRole('alert')).toBeNull();
    expect(screen.getByRole('button', { name: 'Save profile' })).toBeDisabled();
  });

  it('writes back only what was edited, so a change made elsewhere since stays', async () => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    type('Interests', 'vela');
    server.stored = {
      ...server.stored,
      timezone: 'Asia/Tokyo',
      vetoes: [],
      defaultNotify: 'whatsapp',
    };
    save();
    expect(await sent(server)).toMatchObject({
      interests: ['vela'],
      timezone: 'Asia/Tokyo',
      vetoes: [],
      defaultNotify: 'whatsapp',
    });
  });

  it.each([
    ['nothing was typed', 'Name', 'Ada'],
    ['only blanks were added', 'Name', 'Ada '],
    ['a list reads the same', 'Expertise', 'Go, Postgres, '],
  ])('has nothing to send when %s', async (_case, name, value) => {
    const server = serveProfile();
    drawPanel();
    await loaded();
    type(name, value);
    expect(screen.getByRole('button', { name: 'Save profile' })).toBeDisabled();
    save();
    expect(server.sent).toEqual([]);
    expect(holdsTheTab()).toBe(false);
  });

  it('follows a list changed elsewhere under a comma that changed nothing', async () => {
    const server = serveProfile();
    const client = drawPanel();
    await loaded();
    type('Expertise', 'Go, Postgres, ');
    server.stored = { ...server.stored, expertise: ['Rust'] };
    await readAgain(client);
    await waitFor(() => {
      expect(field('Expertise').value).toBe('Rust');
    });
    expect(holdsTheTab()).toBe(false);
  });

  it.each([
    ['a field that was sent', 'Name', 'Bea', 'Ada', true],
    ['a list that was sent', 'Expertise', 'Rust', 'Go, Postgres', true],
    ['a field that was not', 'Company', 'Nuova', 'Aura', false],
  ])(
    'never replaces what is typed during a save: %s',
    async (_case, name, first, again, wasSent) => {
      const server = serveProfile();
      drawPanel();
      await loaded();
      let release: () => void = () => undefined;
      server.hold = new Promise((resolve) => {
        release = resolve;
      });
      type('Role', 'capo');
      if (wasSent) type(name, first);
      save();
      await sent(server);
      if (!wasSent) type(name, first);
      // Back to what it said before the save.
      type(name, again);
      await act(async () => {
        release();
        await server.hold;
      });
      await waitFor(() => {
        expect(server.stored.role).toBe('capo');
        expect(
          screen.getByRole('button', { name: 'Save profile' }).querySelector('svg'),
        ).toHaveClass('lucide-save');
      });
      expect(field(name).value).toBe(again);
      // Still unsaved where the save wrote something else.
      expect(holdsTheTab()).toBe(wasSent);
    },
  );

  it('gives the saved name to who shows it', async () => {
    serveProfile();
    const client = drawPanel();
    await loaded();
    type('Name', 'Bea');
    save();
    await screen.findByText('Profile saved.');
    expect(client.getQueryData(PROFILE_KEY)).toMatchObject({ name: 'Bea' });
    type('Name', 'Bea B');
    expect(screen.queryByText('Profile saved.')).toBeNull();
  });

  it('offers a retry when the profile cannot be loaded', async () => {
    const server = serveProfile();
    server.readStatus = 502;
    drawPanel();
    const retry = await screen.findByRole('button', { name: 'Retry' });
    server.readStatus = 200;
    fireEvent.click(retry);
    expect(await loaded()).toBeTruthy();
  });
});
