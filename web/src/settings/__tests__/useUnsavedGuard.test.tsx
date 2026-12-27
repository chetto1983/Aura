import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createMemoryRouter } from 'react-router';
import { RouterProvider } from 'react-router/dom';
import '../../i18n/i18n';
import { useRoutedSurface } from '../../shell/useRoutedSurface';
import { servePhone, serveSettings } from '../../test/settingsServer';
import SettingsWorkspace from '../SettingsWorkspace';
import { useAreaBar, useAreaChoice } from '../../shell/area/areaShell';

// The question before unsaved text is lost, over the real history and the real workspace; the
// shell is its bar's arrow and one of its choices of page.

function Cockpit() {
  const { surface, setSurface: goTo } = useRoutedSurface();
  const setSurface = useAreaChoice(surface, goTo);
  const { onBack } = useAreaBar(surface);
  return (
    <>
      {onBack === undefined ? null : <button onClick={onBack}>Arrow</button>}
      <button
        onClick={() => {
          setSurface('graph');
        }}
      >
        Graph
      </button>
      {surface === 'settings' ? (
        <SettingsWorkspace onCreateIdentity={vi.fn()} />
      ) : (
        <p>Surface {surface}</p>
      )}
    </>
  );
}

function draw() {
  const { written } = serveSettings({
    '/api/profile': { name: 'Ada', expertise: ['Go'] },
    '/api/mail-alert': { enabled: true, sentence: 'clienti', memory: false, documents: false },
    '/api/push/key': { publicKey: 'BKey' },
    '/api/push/devices': { devices: [] },
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  client.setQueryData(['me'], { identity_id: 'member', capabilities: ['agent.run'] });
  const router = createMemoryRouter([{ path: '*', element: <Cockpit /> }], {
    initialEntries: [
      { pathname: '/', state: { surface: 'chat' } },
      { pathname: '/', state: { surface: 'settings' } },
    ],
    initialIndex: 1,
  });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { router, written };
}
type Router = ReturnType<typeof draw>['router'];

const press = (name: string) => {
  fireEvent.click(screen.getByRole('button', { name }));
};
const question = () => screen.queryByRole('dialog', { name: 'You have unsaved changes' });
const asked = () => screen.findByRole('dialog', { name: 'You have unsaved changes' });
const unquestioned = () =>
  waitFor(() => {
    expect(question()).toBeNull();
  });
const name = () => screen.getByLabelText<HTMLInputElement>('Name');
const back = (router: Router) => act(() => router.navigate(-1));

async function openProfile(text = 'Bea') {
  press('Your profile');
  await screen.findByDisplayValue('Ada');
  fireEvent.change(name(), { target: { value: text } });
}

/** Whether closing the tab now would be asked about. */
function holdsTheTab() {
  const close = new Event('beforeunload', { cancelable: true });
  window.dispatchEvent(close);
  return close.defaultPrevented;
}

const profileShown = () => screen.queryByRole('region', { name: 'Your profile' });

type Way = [string, boolean, (router: Router) => unknown, () => Promise<unknown>];
const list = () => screen.findByRole('navigation', { name: 'Settings' });
const graph = () => screen.findByText('Surface graph');

const WAYS: Way[] = [
  [
    'the arrow',
    true,
    () => {
      press('Arrow');
    },
    list,
  ],
  ['Back', true, back, list],
  [
    'another page of the cockpit, on a phone',
    true,
    () => {
      press('Graph');
    },
    graph,
  ],
  [
    'a row',
    false,
    () => {
      press('Shared links');
    },
    () => screen.findByRole('heading', { level: 1, name: 'Shared links' }),
  ],
  ['Back on a desktop', false, back, () => screen.findByRole('heading', { name: 'Notifications' })],
  [
    'another page of the cockpit',
    false,
    () => {
      press('Graph');
    },
    graph,
  ],
];

describe('the question before unsaved text is lost', () => {
  beforeEach(() => {
    localStorage.clear();
    // Two presses of the arrow within half a second are one (useAreaPage).
    let now = 0;
    vi.spyOn(performance, 'now').mockImplementation(() => (now += 1000));
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it.each(WAYS)('asks on %s, stays, asks again and leaves', async (_way, phone, leave, there) => {
    servePhone(phone);
    const { router } = draw();
    await openProfile();
    const before = router.state.location;

    await leave(router);
    await asked();
    expect(screen.getByText('If you leave now you lose them.')).toBeInTheDocument();
    press('Stay');
    await unquestioned();
    expect(name().value).toBe('Bea');
    expect(profileShown()).not.toBeNull();
    expect(router.state.location.key).toBe(before.key);
    expect(router.state.location.state).toEqual(before.state);

    // A control that is still there once the person has left, where it was one.
    const asker = screen.getByRole('button', { name: 'Graph' });
    asker.focus();
    expect(asker).toHaveFocus();
    await leave(router);
    await asked();
    press('Leave without saving');
    expect(await there()).toBeInTheDocument();
    await unquestioned();
    // Nothing takes the focus back to where the question was asked from.
    await new Promise((restored) => setTimeout(restored, 10));
    expect(document.activeElement).not.toBe(asker);
    expect(profileShown()).toBeNull();
  });

  it('puts the focus back where the person was, on stay', async () => {
    servePhone(true);
    const { router } = draw();
    await openProfile();
    name().focus();
    await back(router);
    await asked();
    press('Stay');
    await waitFor(() => {
      expect(name()).toHaveFocus();
    });
  });

  it('asks once on two Backs in a row, and keeps the text', async () => {
    servePhone(true);
    const { router } = draw();
    await openProfile();
    await back(router);
    await back(router);
    await asked();
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
    press('Stay');
    await unquestioned();
    expect(name().value).toBe('Bea');
    await back(router);
    expect(await asked()).toBeInTheDocument();
  });

  // Android's Back goes to the last watcher, which is the open question's.
  it('stays on the page when the system closes the question', async () => {
    servePhone(true);
    const watchers: { onclose: (() => void) | null }[] = [];
    vi.stubGlobal(
      'CloseWatcher',
      class {
        onclose: (() => void) | null = null;
        constructor() {
          watchers.push(this);
        }
        destroy() {
          this.onclose = null;
        }
      },
    );
    const { router } = draw();
    await openProfile();
    const { key } = router.state.location;
    press('Arrow');
    await asked();
    act(() => {
      watchers.at(-1)?.onclose?.();
    });
    await unquestioned();
    expect(name().value).toBe('Bea');
    expect(router.state.location.key).toBe(key);
  });

  it('does not ask about a form typed back to what it said', async () => {
    servePhone(true);
    draw();
    await openProfile('Ada');
    expect(holdsTheTab()).toBe(false);
    press('Graph');
    expect(await graph()).toBeInTheDocument();
    expect(question()).toBeNull();
  });

  it('holds the tab while the text is unsaved, and lets go once it is saved', async () => {
    servePhone(true);
    const { written } = draw();
    await openProfile();
    expect(holdsTheTab()).toBe(true);
    press('Save profile');
    await screen.findByText('Profile saved.');
    expect(written).toHaveLength(1);
    expect(holdsTheTab()).toBe(false);
    press('Arrow');
    expect(await list()).toBeInTheDocument();
    expect(question()).toBeNull();
  });

  it('goes on by itself once the save it was asking about succeeds', async () => {
    servePhone(true);
    draw();
    await openProfile();
    press('Save profile');
    press('Graph');
    expect(await graph()).toBeInTheDocument();
    expect(question()).toBeNull();
  });

  it.each([
    ['succeeds', 200],
    ['fails', 500],
  ])('does not call the text lost while a save that %s is on its way', async (_end, status) => {
    servePhone(true);
    draw();
    await openProfile();
    const served = fetch;
    let answer: () => void = () => undefined;
    const answered = new Promise<void>((resolve) => {
      answer = resolve;
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method !== 'PUT') return served(input, init);
        await answered;
        return new Response(init.body as string, { status });
      }),
    );
    press('Save profile');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save profile' })).toBeDisabled();
    });
    press('Graph');
    const waiting = await screen.findByRole('dialog', { name: 'Saving your changes' });
    expect(waiting).toHaveTextContent('You will go on as soon as they are saved.');
    expect(screen.queryByText('If you leave now you lose them.')).toBeNull();
    await act(async () => {
      answer();
      await answered;
    });
    if (status === 200) {
      expect(await graph()).toBeInTheDocument();
      expect(question()).toBeNull();
      return;
    }
    expect(await asked()).toHaveTextContent('They could not be saved.');
    press('Stay');
    await unquestioned();
    expect(name().value).toBe('Bea');
  });

  /** The profile's save is answered only when the test says, with this status. */
  function holdTheProfile(status: number) {
    const served = fetch;
    let release: () => void = () => undefined;
    const answered = new Promise<void>((resolve) => {
      release = resolve;
    });
    vi.stubGlobal(
      'fetch',
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method !== 'PUT') return served(input, init);
        await answered;
        return status === 400
          ? new Response('profile: field too long', { status })
          : new Response(init.body as string, { status });
      }),
    );
    return () =>
      act(async () => {
        release();
        await answered;
      });
  }

  async function saveThenWaitForIt() {
    press('Save profile');
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Save profile' })).toBeDisabled();
    });
  }

  const LOST =
    'What you typed after pressing Save is not part of it: if you leave now you lose it.';
  const role = () => screen.getByLabelText<HTMLInputElement>('Role');
  const typeRole = (value: string) => {
    fireEvent.change(role(), { target: { value } });
  };

  it.each([
    [
      'another field',
      () => {
        typeRole('capo');
      },
    ],
    [
      'one field typed back, with another still unsaved',
      () => {
        fireEvent.change(name(), { target: { value: 'Ada' } });
      },
    ],
  ])('says what leaving during a save would lose: %s', async (_case, later) => {
    servePhone(true);
    draw();
    await openProfile();
    typeRole('tester');
    const answer = holdTheProfile(200);
    await saveThenWaitForIt();
    later();
    press('Graph');
    expect(await screen.findByRole('dialog', { name: 'Saving your changes' })).toHaveTextContent(
      LOST,
    );
    press('Leave without waiting');
    expect(await graph()).toBeInTheDocument();
    await answer();
  });

  it('goes to the refused field after "stay", when it was refused under the question', async () => {
    servePhone(true);
    draw();
    await openProfile('x'.repeat(600));
    const answer = holdTheProfile(400);
    await saveThenWaitForIt();
    press('Graph');
    await screen.findByRole('dialog', { name: 'Saving your changes' });
    await answer();
    await asked();
    press('Stay');
    await waitFor(() => {
      expect(name()).toHaveFocus();
    });
    expect(name()).toHaveAccessibleDescription(/Name is too long/);
  });

  it('never says the text is lost once the save it waited for has succeeded', async () => {
    servePhone(true);
    draw();
    await openProfile();
    const answer = holdTheProfile(200);
    await saveThenWaitForIt();
    press('Graph');
    await screen.findByRole('dialog', { name: 'Saving your changes' });
    const shown: string[] = [];
    const watch = new MutationObserver((records) => {
      for (const record of records) {
        for (const added of record.addedNodes) shown.push(added.textContent ?? '');
        if (record.type === 'characterData') shown.push(record.target.textContent ?? '');
      }
    });
    watch.observe(document.body, { subtree: true, childList: true, characterData: true });
    await answer();
    expect(await graph()).toBeInTheDocument();
    watch.disconnect();
    expect(shown.join()).not.toContain('If you leave now you lose them.');
  });

  it('still asks after a save that failed', async () => {
    servePhone(true);
    draw();
    await openProfile();
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new TypeError('Failed to fetch'))),
    );
    press('Save profile');
    await screen.findByText(/Couldn't save/);
    expect(holdsTheTab()).toBe(true);
    press('Graph');
    expect(await asked()).toBeInTheDocument();
  });

  it('lets an address change under the page go by', async () => {
    servePhone(true);
    const { router } = draw();
    await openProfile();
    await act(() =>
      router.navigate('/c/abc', { replace: true, state: router.state.location.state as unknown }),
    );
    expect(router.state.location.pathname).toBe('/c/abc');
    expect(question()).toBeNull();
    expect(name().value).toBe('Bea');
  });

  describe('for the words of the mail alerts', () => {
    const words = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Alert me for…' });

    async function openWords() {
      press('Notifications');
      const row = screen.getByRole('button', { name: 'Which mail matters' });
      await waitFor(() => {
        expect(row).toBeEnabled();
      });
      fireEvent.click(row);
      await screen.findByDisplayValue('clienti');
      fireEvent.change(words(), { target: { value: 'fornitori' } });
    }

    it('asks before Back loses them', async () => {
      servePhone(true);
      const { router } = draw();
      await openWords();
      expect(holdsTheTab()).toBe(true);
      await back(router);
      await asked();
      press('Stay');
      await unquestioned();
      expect(words().value).toBe('fornitori');
      await back(router);
      await asked();
      press('Leave without saving');
      expect(await screen.findByRole('region', { name: 'Notifications' })).toBeInTheDocument();
    });

    it('does not ask once they are saved', async () => {
      servePhone(true);
      const { router } = draw();
      await openWords();
      press('Save');
      await waitFor(() => {
        expect(holdsTheTab()).toBe(false);
      });
      await back(router);
      expect(await screen.findByRole('region', { name: 'Notifications' })).toBeInTheDocument();
      expect(question()).toBeNull();
    });
  });
});
