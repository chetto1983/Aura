import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ReactNode } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import '../../i18n/i18n';
import { Drawer } from '../../shell/Drawer';
import {
  closeRequest,
  liveWatchers,
  stubCloseWatcher,
} from '../../shell/__tests__/closeWatcherStub';
import { ConversationSidebar } from '../ConversationSidebar';
import type { Conversation, SearchResult } from '../useConversations';
import { pickFromListMenu } from '../../test/listMenu';

function conv(over: Partial<Conversation> & Pick<Conversation, 'ID'>): Conversation {
  return {
    Title: '',
    TitleSet: false,
    IdentityID: 'op-1',
    Status: 'active',
    Model: 'deepseek-v4',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-06-17T10:00:00Z',
    ...over,
  };
}

const ROWS: Conversation[] = [
  conv({ ID: 'c-recent', Title: 'Latest run', TitleSet: true }),
  conv({ ID: 'c-older', Title: 'Older run', TitleSet: true }),
];

const ARCHIVED: Conversation = conv({
  ID: 'c-arch',
  Title: 'Archived run',
  TitleSet: true,
  Status: 'archived',
});

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input;
  if (input instanceof URL) return input.href;
  return input.url;
}

interface FetchLog {
  readonly url: string;
  readonly method: string;
}

// A fetch double: list (recent-first as the server returns it) + 204 on mutations.
// Returns the included-archived list when ?archived=true. The search and export routes
// (fix-plan 2.10: Markdown bytes named via Content-Disposition) answer before the list
// branch, since all three are GET /api/conversations….
function stubFetch(
  log: FetchLog[],
  { hits = [], exportStatus = 200 }: { hits?: SearchResult[]; exportStatus?: number } = {},
) {
  return vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = urlOf(input);
    const method = init?.method ?? 'GET';
    log.push({ url, method });
    if (url.includes('/api/conversations/search')) {
      return Promise.resolve(new Response(JSON.stringify(hits), { status: 200 }));
    }
    if (method === 'GET' && url.endsWith('/export')) {
      if (exportStatus !== 200) {
        return Promise.resolve(new Response('not found', { status: exportStatus }));
      }
      return Promise.resolve(
        new Response('# export', {
          status: 200,
          headers: {
            'Content-Disposition': `attachment; filename="latest-run.md"; filename*=UTF-8''latest-run.md`,
          },
        }),
      );
    }
    if (method === 'GET' && url.includes('/api/conversations')) {
      const body = url.includes('archived=true') ? [...ROWS, ARCHIVED] : ROWS;
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }
    // rename/archive/unarchive/delete → 204 No Content.
    return Promise.resolve(new Response(null, { status: 204 }));
  });
}

function renderSidebar(props?: {
  activeId?: string;
  onSelect?: (id: string) => void;
  onOpenHit?: (id: string, seq: number) => void;
  /** What holds the sidebar, as the drawer does on a phone. */
  inside?: (sidebar: ReactNode) => ReactNode;
}) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>
      <MemoryRouter>{children}</MemoryRouter>
    </QueryClientProvider>
  );
  const sidebar = (
    <ConversationSidebar
      activeId={props?.activeId ?? ''}
      onSelect={props?.onSelect ?? (() => undefined)}
      onOpenHit={props?.onOpenHit ?? (() => undefined)}
      onNew={() => undefined}
    />
  );
  return render(props?.inside?.(sidebar) ?? sidebar, { wrapper: Wrapper });
}

// The listitem for a given conversation title (scoped action queries).
function rowFor(title: string): HTMLElement {
  return screen.getByText(title).closest('li') as HTMLElement;
}

function openActions(title: string): HTMLElement {
  const row = rowFor(title);
  fireEvent.click(within(row).getByRole('button', { name: 'Conversation actions' }));
  return screen.getByRole('menu', { name: 'Conversation actions' });
}

describe('ConversationSidebar (CHAT-02 / D-07)', () => {
  let log: FetchLog[];
  beforeEach(() => {
    log = [];
    vi.stubGlobal('fetch', stubFetch(log));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('closes the actions menu on the system Back, and takes Escape for itself', async () => {
    stubCloseWatcher();
    renderSidebar();
    await screen.findByText('Latest run');

    openActions('Latest run');
    expect(liveWatchers()).toHaveLength(1);
    act(() => {
      closeRequest();
    });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(liveWatchers()).toHaveLength(0);

    // An Escape left unprevented would go on to whatever layer is below, as a close request.
    openActions('Latest run');
    expect(fireEvent.keyDown(window, { key: 'Escape' })).toBe(false);
    expect(screen.queryByRole('menu')).toBeNull();
    expect(liveWatchers()).toHaveLength(0);
  });

  it.each([
    ['Back', closeRequest],
    [
      'Escape',
      () => {
        const inside = screen.queryByRole('menuitem', { name: 'Rename' });
        fireEvent.keyDown(inside ?? screen.getByRole('dialog'), { key: 'Escape' });
      },
    ],
  ])('gives %s to the actions menu before the drawer that holds it', async (_how, ask) => {
    stubCloseWatcher();
    const onClose = vi.fn();
    renderSidebar({
      inside: (sidebar) => (
        <Drawer open title="Navigation" side="left" onClose={onClose}>
          {sidebar}
        </Drawer>
      ),
    });
    await screen.findByText('Latest run');
    openActions('Latest run');

    act(() => {
      ask();
    });
    expect(screen.queryByRole('menu')).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    act(() => {
      ask();
    });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it('announces a pending list via a role=status skeleton (loading state)', async () => {
    // The list request hangs → useConversations stays pending → the loading skeleton renders.
    // The wrapper is a live region (role=status) so assistive tech announces the loading state.
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => undefined)),
    );
    renderSidebar();
    const status = await screen.findByRole('status', { name: 'Loading conversations...' });
    expect(status.querySelectorAll('.skeleton-block').length).toBeGreaterThanOrEqual(2);
  });

  it('renders the conversation rows recent-first over GET /api/conversations', async () => {
    renderSidebar();
    await waitFor(() => {
      expect(screen.getByText('Latest run')).toBeTruthy();
    });
    expect(screen.getByText('Latest run').closest('[data-slot="card"]')).toBeNull();
    expect(
      within(rowFor('Latest run')).getByRole('button', { name: 'Conversation actions' }),
    ).toBeTruthy();
    expect(
      within(rowFor('Latest run')).getByRole('button', { name: 'Conversation actions' }).className,
    ).toContain('size-[44px]');
    expect(within(rowFor('Latest run')).queryByRole('button', { name: 'Rename' })).toBeNull();
    // The store returns recent-first; the rendered order preserves it.
    const titles = screen.getAllByText(/run$/).map((el) => el.textContent);
    expect(titles).toEqual(['Latest run', 'Older run']);
    // Archived rows hidden until the toggle (no ?archived=true yet).
    expect(screen.queryByText('Archived run')).toBeNull();
  });

  it('marks the active row aria-current', async () => {
    renderSidebar({ activeId: 'c-older' });
    const row = await screen.findByRole('button', { name: 'Older run' });
    expect(row.getAttribute('aria-current')).toBe('true');
  });

  it('shows archived rows after the include-archived toggle', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    pickFromListMenu('Show archived');
    await waitFor(() => {
      expect(screen.getByText('Archived run')).toBeTruthy();
    });
    expect(log.some((c) => c.url.includes('archived=true'))).toBe(true);
  });

  it('selects a conversation when its row is clicked', async () => {
    const onSelect = vi.fn();
    renderSidebar({ onSelect });
    const row = await screen.findByRole('button', { name: 'Latest run' });
    fireEvent.click(row);
    expect(onSelect).toHaveBeenCalledWith('c-recent');
  });

  it('renders the row actions menu outside the scrollable conversation list', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    const row = rowFor('Latest run');
    const menu = openActions('Latest run');

    expect(row.contains(menu)).toBe(false);
    expect(menu.parentElement).toBe(document.body);
    expect(menu.className).toContain('fixed');
  });

  it('inline-renames a conversation → POST /rename', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(within(openActions('Latest run')).getByRole('menuitem', { name: 'Rename' }));
    const input = screen.getByRole('textbox', { name: 'Conversation title' });
    fireEvent.change(input, { target: { value: 'Renamed run' } });
    fireEvent.keyDown(input, { key: 'Enter', code: 'Enter' });
    await waitFor(() => {
      expect(log.some((c) => c.method === 'POST' && c.url.endsWith('/c-recent/rename'))).toBe(true);
    });
  });

  it('Escape cancels an inline rename without a POST', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(within(openActions('Latest run')).getByRole('menuitem', { name: 'Rename' }));
    const input = screen.getByRole('textbox', { name: 'Conversation title' });
    fireEvent.change(input, { target: { value: 'Discarded' } });
    fireEvent.keyDown(input, { key: 'Escape', code: 'Escape' });
    // Editing closed, the title row is back, no rename hit the wire.
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Latest run' })).toBeTruthy();
    });
    expect(log.some((c) => c.url.includes('/rename'))).toBe(false);
  });

  it('does not POST a rename when the draft is blank (commit no-op)', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(within(openActions('Latest run')).getByRole('menuitem', { name: 'Rename' }));
    const input = screen.getByRole('textbox', { name: 'Conversation title' });
    fireEvent.change(input, { target: { value: '   ' } });
    fireEvent.keyDown(input, { key: 'Enter', code: 'Enter' });
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Latest run' })).toBeTruthy();
    });
    expect(log.some((c) => c.url.includes('/rename'))).toBe(false);
  });

  it('archives via the reversible primary action → POST /archive', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(within(openActions('Latest run')).getByRole('menuitem', { name: 'Archive' }));
    await waitFor(() => {
      expect(log.some((c) => c.method === 'POST' && c.url.endsWith('/c-recent/archive'))).toBe(
        true,
      );
    });
  });

  it('unarchives an archived row → POST /unarchive', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    pickFromListMenu('Show archived');
    await screen.findByText('Archived run');
    fireEvent.click(
      within(openActions('Archived run')).getByRole('menuitem', { name: 'Unarchive' }),
    );
    await waitFor(() => {
      expect(log.some((c) => c.method === 'POST' && c.url.endsWith('/c-arch/unarchive'))).toBe(
        true,
      );
    });
  });

  it('gates hard delete behind a confirm dialog: DELETE never fires before confirm; Esc cancels; confirm not default-focused', async () => {
    renderSidebar();
    await screen.findByText('Latest run');

    // "Delete permanently" opens the dialog — but does NOT fire DELETE.
    fireEvent.click(
      within(openActions('Latest run')).getByRole('menuitem', { name: 'Delete permanently' }),
    );
    const dialog = await screen.findByRole('dialog');
    expect(screen.getByText('Delete conversation?')).toBeTruthy();
    expect(rowFor('Latest run').contains(dialog)).toBe(false);
    expect(dialog.parentElement).toBe(document.body);
    expect(dialog.className).toContain('left-[50%]');
    expect(dialog.className).toContain('top-[50%]');
    expect(log.some((c) => c.method === 'DELETE')).toBe(false);

    // Cancel ("Keep conversation") is the default focus, NOT the danger confirm.
    const cancel = within(dialog).getByRole('button', { name: 'Keep conversation' });
    expect(document.activeElement).toBe(cancel);

    // Esc cancels the dialog without deleting.
    fireEvent.keyDown(document, { key: 'Escape', code: 'Escape' });
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).toBeNull();
    });
    expect(log.some((c) => c.method === 'DELETE')).toBe(false);
  });

  it('confirming the dialog fires DELETE /api/conversations/{id}', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(
      within(openActions('Latest run')).getByRole('menuitem', { name: 'Delete permanently' }),
    );
    const dialog = await screen.findByRole('dialog');
    // The confirm button inside the dialog (also labelled "Delete permanently").
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete permanently' }));
    await waitFor(() => {
      expect(
        log.some((c) => c.method === 'DELETE' && c.url.endsWith('/api/conversations/c-recent')),
      ).toBe(true);
    });
  });

  it('exports a conversation to Markdown → GET /export downloads the served filename', async () => {
    const createUrl = vi.fn(() => 'blob:mock');
    const revokeUrl = vi.fn();
    URL.createObjectURL = createUrl;
    URL.revokeObjectURL = revokeUrl;
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => undefined);

    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(
      within(openActions('Latest run')).getByRole('menuitem', { name: 'Export (Markdown)' }),
    );

    await waitFor(() => {
      expect(
        log.some((c) => c.method === 'GET' && c.url.endsWith('/api/conversations/c-recent/export')),
      ).toBe(true);
    });
    await waitFor(() => {
      expect(click).toHaveBeenCalledTimes(1);
    });
    expect(createUrl).toHaveBeenCalledTimes(1);
    expect(revokeUrl).toHaveBeenCalledWith('blob:mock');
    click.mockRestore();
  });

  it('surfaces an export failure non-blockingly (console) without crashing the menu', async () => {
    vi.stubGlobal('fetch', stubFetch(log, { exportStatus: 404 }));
    const consoleError = vi.spyOn(console, 'error').mockImplementation(() => undefined);
    const createUrl = vi.fn(() => 'blob:mock');
    URL.createObjectURL = createUrl;

    renderSidebar();
    await screen.findByText('Latest run');
    fireEvent.click(
      within(openActions('Latest run')).getByRole('menuitem', { name: 'Export (Markdown)' }),
    );

    await waitFor(() => {
      expect(consoleError).toHaveBeenCalledWith(
        'aura: conversation export failed',
        expect.any(Error),
      );
    });
    expect(createUrl).not.toHaveBeenCalled();
    // The sidebar stays alive: rows still render and the menu can reopen.
    expect(screen.getByText('Latest run')).toBeTruthy();
    expect(openActions('Latest run')).toBeTruthy();
    consoleError.mockRestore();
  });

  it('shows only the heading when there are no conversations', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
    );
    renderSidebar();
    await waitFor(() => {
      expect(screen.queryByRole('status')).toBeNull();
    });
    expect(screen.getByRole('heading', { name: 'Secondary chats' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /run$/ })).toBeNull();
  });

  it('shows the error state when the list fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.reject(new Error('down'))),
    );
    renderSidebar();
    await waitFor(() => {
      expect(screen.getByRole('alert')).toBeTruthy();
    });
  });
});

// The match sits deep in the first hit, past the two lines a row shows from its start.
const DEEP_HIT = `Ciao Aura, ${'parole '.repeat(12)}the meteo report says sunny`;

// Hit order differs from list order (c-recent, c-older, c-arch), c-older has two hits,
// and c-arch is archived: the rows must follow the hits, once each, archived included.
const HITS: SearchResult[] = [
  { ConversationID: 'c-arch', Seq: 2, Content: 'an archived meteo note', Similarity: 0.9 },
  { ConversationID: 'c-older', Seq: 4, Content: DEEP_HIT, Similarity: 0.8 },
  { ConversationID: 'c-older', Seq: 9, Content: 'meteo again', Similarity: 0.7 },
];

describe('ConversationSidebar search (the query filters the list)', () => {
  let log: FetchLog[];
  beforeEach(() => {
    log = [];
    vi.stubGlobal('fetch', stubFetch(log, { hits: HITS }));
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  function search(query: string) {
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search conversations' }), {
      target: { value: query },
    });
  }

  it('shows only the conversations with a hit, once each and in hit order, as rows', async () => {
    renderSidebar();
    await screen.findByText('Latest run');
    search('meteo');
    await screen.findByRole('button', { name: 'Older run' });
    const titles = screen
      .getAllByRole('button', { name: /run$/ })
      .map((b) => b.getAttribute('aria-label'));
    expect(titles).toEqual(['Archived run', 'Older run']);
    expect(screen.queryByText('Latest run')).toBeNull();
    expect(screen.queryByRole('heading')).toBeNull();
    expect(log.some((c) => c.url.includes('archived=true'))).toBe(true);
    // Each result is a normal row with its actions menu.
    expect(
      within(rowFor('Older run')).getByRole('button', { name: 'Conversation actions' }),
    ).toBeTruthy();
    // The first hit's snippet, cut to the match, highlights it in a <mark>.
    const snippet = within(rowFor('Older run')).getByText(/report says sunny/).parentElement;
    expect(snippet?.textContent).toMatch(/^….*meteo report says sunny$/);
    expect(snippet?.textContent).not.toContain('Ciao Aura');
    expect(snippet?.querySelector('mark')?.textContent).toBe('meteo');
    expect(within(rowFor('Older run')).queryByText(/meteo again/)).toBeNull();
  });

  it('opens the thread at the matched turn when a result is clicked', async () => {
    const onSelect = vi.fn();
    const onOpenHit = vi.fn();
    renderSidebar({ onSelect, onOpenHit });
    search('meteo');
    fireEvent.click(await screen.findByRole('button', { name: 'Older run' }));
    expect(onOpenHit).toHaveBeenCalledWith('c-older', 4);
    expect(onSelect).not.toHaveBeenCalled();
  });

  it('deletes a conversation found by search through the confirm dialog', async () => {
    renderSidebar();
    search('meteo');
    await screen.findByRole('button', { name: 'Older run' });
    fireEvent.click(
      within(openActions('Older run')).getByRole('menuitem', { name: 'Delete permanently' }),
    );
    const dialog = await screen.findByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete permanently' }));
    await waitFor(() => {
      expect(
        log.some((c) => c.method === 'DELETE' && c.url.endsWith('/api/conversations/c-older')),
      ).toBe(true);
    });
  });

  it('marks the active result aria-current and describes it by its snippet', async () => {
    renderSidebar({ activeId: 'c-older' });
    search('meteo');
    const row = await screen.findByRole('button', { name: 'Older run' });
    expect(row.getAttribute('aria-current')).toBe('true');
    const snippetId = row.getAttribute('aria-describedby');
    expect(snippetId).toBeTruthy();
    expect(document.getElementById(snippetId ?? '')?.textContent).toMatch(
      /meteo report says sunny$/,
    );
  });

  it('select all while searching takes only the listed results', async () => {
    renderSidebar();
    search('meteo');
    await screen.findByRole('button', { name: 'Older run' });
    pickFromListMenu('Select conversations');
    expect(
      screen
        .getAllByRole('checkbox', { name: /^Select .* run$/ })
        .map((c) => c.getAttribute('aria-label')),
    ).toEqual(['Select Archived run', 'Select Older run']);
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select all listed conversations' }));
    expect(screen.getByText('2 selected')).toBeTruthy();
    expect(screen.queryByRole('checkbox', { name: 'Select Latest run' })).toBeNull();
  });

  it('shows an error, not No matches, when the search fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) =>
        urlOf(input).includes('/api/conversations/search')
          ? Promise.resolve(new Response('boom', { status: 500 }))
          : Promise.resolve(new Response(JSON.stringify(ROWS), { status: 200 })),
      ),
    );
    renderSidebar();
    search('meteo');
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain("The search didn't run. Try again.");
    expect(screen.queryByText('No matches')).toBeNull();
  });

  it('restores the list when the query is cleared', async () => {
    renderSidebar();
    search('meteo');
    await screen.findByRole('button', { name: 'Older run' });
    search('  ');
    await screen.findByText('Latest run');
    expect(screen.getByRole('heading', { name: 'Secondary chats' })).toBeTruthy();
    expect(screen.queryByText('Archived run')).toBeNull();
    expect(document.querySelector('mark')).toBeNull();
  });

  it('announces an in-flight search via a role=status skeleton', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL) =>
        urlOf(input).includes('/api/conversations/search')
          ? new Promise<Response>(() => undefined)
          : Promise.resolve(new Response('[]', { status: 200 })),
      ),
    );
    renderSidebar();
    search('meteo');
    const status = await screen.findByRole('status', { name: 'Searching...' });
    expect(status.querySelectorAll('.skeleton-block')).toHaveLength(2);
  });

  it('shows the No matches empty state with the query interpolated', async () => {
    vi.stubGlobal('fetch', stubFetch(log));
    renderSidebar();
    search('zzz');
    await screen.findByText('No matches');
    expect(screen.getByText(/No conversations contain "zzz"/)).toBeTruthy();
    expect(screen.queryByText('Latest run')).toBeNull();
  });
});
