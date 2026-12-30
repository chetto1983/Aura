import { lazy, StrictMode, Suspense } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import {
  createBrowserRouter,
  createMemoryRouter,
  Link,
  NavigationType,
  useBlocker,
  useLocation,
} from 'react-router';
import { RouterProvider } from 'react-router/dom';
import { afterEach, expect, it, vi } from 'vitest';
import { MODES, type SurfaceIntent } from './modes';
import { conversationLink, isOpenDocument, useRoutedSurface } from './useRoutedSurface';

afterEach(() => {
  localStorage.clear();
});
function Shell() {
  const { surface, setSurface } = useRoutedSurface();
  return (
    <>
      <p>{surface}</p>
      <button
        onClick={() => {
          setSurface('board');
        }}
      >
        Board
      </button>
      <button
        onClick={() => {
          setSurface('documents');
        }}
      >
        Documents
      </button>
      {surface === 'documents' && <DirtyDocument />}
    </>
  );
}
function DirtyDocument() {
  const blocker = useBlocker(true);
  return (
    <>
      <input defaultValue="draft" aria-label="Document draft" />
      {blocker.state === 'blocked' && (
        <>
          <button
            onClick={() => {
              blocker.reset();
            }}
          >
            Keep editing
          </button>
          <button
            onClick={() => {
              blocker.proceed();
            }}
          >
            Leave
          </button>
        </>
      )}
    </>
  );
}
it('preserves a routed dirty document when a global mode or browser Back is blocked', async () => {
  const router = createMemoryRouter([{ path: '/*', element: <Shell /> }], {
    initialEntries: ['/', '/documents/document/d1'],
    initialIndex: 1,
  });
  render(<RouterProvider router={router} />);
  fireEvent.change(screen.getByLabelText('Document draft'), { target: { value: 'unsaved' } });
  fireEvent.click(screen.getByRole('button', { name: 'Board' }));
  expect(screen.getByLabelText('Document draft')).toHaveProperty('value', 'unsaved');
  fireEvent.click(screen.getByRole('button', { name: 'Keep editing' }));
  await act(() => router.navigate(-1));
  expect(screen.getByLabelText('Document draft')).toHaveProperty('value', 'unsaved');
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name: 'Leave' }));
    await Promise.resolve();
  });
  expect(screen.queryByLabelText('Document draft')).toBeNull();
  expect(screen.getByText('board')).toBeTruthy();
});

const PAGES = ['chat', 'posta', 'board', 'crm', 'settings', 'documents'] as const;
const LazyForever = lazy(() => new Promise<never>(() => undefined));

function Cockpit({
  modes,
  slow,
}: {
  readonly modes: readonly SurfaceIntent[];
  readonly slow?: SurfaceIntent | undefined;
}) {
  const { surface, setSurface } = useRoutedSurface(modes);
  const location = useLocation();
  return (
    <>
      <output>{surface}</output>
      <p data-testid="where">{location.pathname + location.search}</p>
      <p data-testid="state">{JSON.stringify(location.state)}</p>
      {PAGES.map((page) => (
        <button
          key={page}
          onClick={() => {
            setSurface(page);
          }}
        >
          {page}
        </button>
      ))}
      <button
        onClick={() => {
          setSurface('chat', '/c/new');
        }}
      >
        open
      </button>
      <Suspense fallback={<p>loading</p>}>{surface === slow && <LazyForever />}</Suspense>
    </>
  );
}

type Entry = string | { readonly pathname: string; readonly state?: unknown };

function cockpit(
  entries: Entry[],
  options: { modes?: readonly SurfaceIntent[]; slow?: SurfaceIntent; strict?: boolean } = {},
) {
  const router = createMemoryRouter(
    [{ path: '*', element: <Cockpit modes={options.modes ?? MODES} slow={options.slow} /> }],
    { initialEntries: entries, initialIndex: entries.length - 1 },
  );
  const pushes: string[] = [];
  let seen = router.state.location.key;
  router.subscribe(({ location, historyAction, navigation }) => {
    if (navigation.state !== 'idle' || location.key === seen) return;
    seen = location.key;
    if (historyAction === NavigationType.Push) pushes.push(location.pathname);
  });
  const app = <RouterProvider router={router} />;
  render(options.strict ? <StrictMode>{app}</StrictMode> : app);
  return { router, pushes };
}

const shown = () => document.querySelector('output')?.textContent;
const where = () => screen.getByTestId('where').textContent;

async function tap(name: string) {
  await act(async () => {
    fireEvent.click(screen.getByRole('button', { name }));
    await Promise.resolve();
  });
}

async function go(router: ReturnType<typeof cockpit>['router'], delta: number) {
  await act(() => router.navigate(delta));
}

it('walks back and forward through the pages, one entry each', async () => {
  const { router, pushes } = cockpit(['/']);
  await tap('posta');
  await tap('board');
  expect(pushes).toEqual(['/', '/']);
  await go(router, -1);
  expect(shown()).toBe('posta');
  await go(router, -1);
  expect(shown()).toBe('chat');
  await go(router, 1);
  expect(shown()).toBe('posta');
  expect(sessionStorage.getItem('aura.shell.surface')).toBe('posta');
});

it.each(['documents', 'board'])('returns from Settings to %s', async (page) => {
  const { router } = cockpit(['/']);
  await tap(page);
  await tap('settings');
  expect(shown()).toBe('settings');
  await go(router, -1);
  expect(shown()).toBe(page);
});

it('keeps the address of the conversation across pages', async () => {
  const { router } = cockpit(['/c/abc']);
  await tap('posta');
  expect(where()).toBe('/c/abc');
  await go(router, -1);
  expect(where()).toBe('/c/abc');
  expect(shown()).toBe('chat');
});

it.each(['posta', 'documents'])('opens a conversation from %s in one entry', async (page) => {
  const { router, pushes } = cockpit(['/']);
  await tap(page);
  await tap('open');
  expect(pushes).toHaveLength(2);
  expect(where()).toBe('/c/new');
  expect(shown()).toBe('chat');
  await go(router, -1);
  expect(shown()).toBe(page);
});

it('adds nothing for the page and address already shown', async () => {
  const { pushes } = cockpit(['/c/new']);
  await tap('chat');
  await tap('open');
  await tap('board');
  await tap('board');
  await tap('documents');
  await tap('documents');
  expect(pushes).toEqual(['/c/new', '/documents']);
});

it('opens the stored page on a first load without growing the history', async () => {
  sessionStorage.setItem('aura.shell.surface', 'crm');
  window.history.replaceState(null, '', '/');
  const before = window.history.length;
  const router = createBrowserRouter([{ path: '*', element: <Cockpit modes={MODES} /> }]);
  await act(async () => {
    render(<RouterProvider router={router} />);
    await Promise.resolve();
  });
  expect(shown()).toBe('crm');
  expect(window.history.length).toBe(before);
  expect(window.history.state).toMatchObject({ usr: { surface: 'crm' } });
  router.dispose();
});

it.each([{ surface: 5 }, { surface: 'displays' }, null, 'board', { other: 1 }])(
  'falls back to the stored page for the state %j',
  (state) => {
    sessionStorage.setItem('aura.shell.surface', 'crm');
    cockpit([{ pathname: '/', state }]);
    expect(shown()).toBe('crm');
  },
);

it('keeps the other keys of the state, stamping an entry once', async () => {
  const { router } = cockpit([{ pathname: '/', state: { other: 1 } }], { strict: true });
  await act(() => Promise.resolve());
  expect(screen.getByTestId('state').textContent).toBe('{"other":1,"surface":"chat"}');
  const stamped = router.state.location.key;
  await act(() => Promise.resolve());
  expect(router.state.location.key).toBe(stamped);
  await tap('board');
  expect(screen.getByTestId('state').textContent).toBe('{"other":1,"surface":"board"}');
});

it('shows the last page on an entry that names none, as a hash link makes', async () => {
  sessionStorage.setItem('aura.shell.surface', 'crm');
  const { router } = cockpit(['/']);
  await tap('posta');
  await act(() => router.navigate('#note'));
  expect(shown()).toBe('posta');
});

it('restores the documents page on a first load of the home address', async () => {
  sessionStorage.setItem('aura.shell.surface', 'documents');
  const { pushes } = cockpit(['/'], { strict: true });
  await act(() => Promise.resolve());
  expect(where()).toBe('/documents');
  expect(shown()).toBe('documents');
  expect(pushes).toEqual([]);
});

it('opens anew on the chat, whatever an earlier opening left behind', async () => {
  localStorage.setItem('aura.shell.surface', 'crm');
  cockpit(['/']);
  await act(() => Promise.resolve());
  expect(shown()).toBe('chat');
  expect(localStorage.getItem('aura.shell.surface')).toBeNull();
});

it('works with no storage', async () => {
  vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
    throw new Error('blocked');
  });
  vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
    throw new Error('blocked');
  });
  vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
    throw new Error('blocked');
  });
  const { router } = cockpit(['/']);
  await tap('board');
  await tap('crm');
  await go(router, -1);
  expect(shown()).toBe('board');
  vi.restoreAllMocks();
});

it('never shows a page this identity may not see, whatever the entry says', async () => {
  const member = MODES.filter((mode) => mode !== 'governance');
  const { pushes } = cockpit([{ pathname: '/', state: { surface: 'governance' } }], {
    modes: member,
  });
  await act(() => Promise.resolve());
  expect(shown()).toBe('chat');
  await tap('chat');
  expect(pushes).toEqual([]);
});

it('takes the second of two taps while the first page is still loading', async () => {
  cockpit(['/'], { slow: 'board' });
  await tap('board');
  expect(screen.getByText('loading')).toBeTruthy();
  await tap('chat');
  expect(shown()).toBe('chat');
});

it('keeps the document as the stored page while a dirty document refuses to be left', async () => {
  sessionStorage.setItem('aura.shell.surface', 'documents');
  const router = createMemoryRouter([{ path: '/*', element: <Shell /> }], {
    initialEntries: ['/documents/document/d1'],
  });
  render(<RouterProvider router={router} />);
  await tap('Board');
  await tap('Keep editing');
  expect(router.state.location.pathname).toBe('/documents/document/d1');
  expect(screen.getByLabelText('Document draft')).toBeTruthy();
  expect(sessionStorage.getItem('aura.shell.surface')).toBe('documents');
});

it.each([
  ['a cold open of a conversation', '/c/abc', 'chat'],
  ['a reload of a conversation', { pathname: '/c/abc', state: { surface: 'posta' } }, 'posta'],
  ['a cold open of the home address', '/', 'posta'],
])('takes %s for the right page', async (_case, entry, page) => {
  sessionStorage.setItem('aura.shell.surface', 'posta');
  cockpit([entry]);
  await act(() => Promise.resolve());
  expect(shown()).toBe(page);
});

it('keeps the live page on a later conversation entry that names none', async () => {
  const { router } = cockpit(['/c/abc']);
  await tap('posta');
  await act(() => router.navigate('/c/def'));
  expect(shown()).toBe('posta');
  expect(screen.getByTestId('state').textContent).toBe('{"surface":"posta"}');
});

it('knows an open document from the lists of documents', () => {
  expect(isOpenDocument('/documents/document/d1')).toBe(true);
  for (const address of ['/documents', '/documents/inbox', '/documents/document', '/c/documents'])
    expect(isOpenDocument(address)).toBe(false);
});

function LinkTo({ id }: { readonly id: string }) {
  const location = useLocation();
  return <Link {...conversationLink(id, location)}>to {id}</Link>;
}

it.each([
  ['the chat already shows it', 'chat', 'a', 'REPLACE'],
  ['the chat shows another', 'chat', 'b', 'PUSH'],
  ['another page keeps its address', 'crm', 'a', 'PUSH'],
])('links to a conversation when %s', async (_, surface, id, action) => {
  const router = createMemoryRouter([{ path: '*', element: <LinkTo id={id} /> }], {
    initialEntries: [{ pathname: '/c/a', state: { surface } }],
  });
  render(<RouterProvider router={router} />);
  await act(async () => {
    fireEvent.click(screen.getByRole('link'));
    await Promise.resolve();
  });
  expect(router.state.historyAction).toBe(action);
  expect(router.state.location.pathname).toBe(`/c/${id}`);
  expect(router.state.location.state).toEqual({ surface: 'chat' });
});
