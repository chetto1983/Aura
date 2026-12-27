import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { Drawer } from '../../shell/Drawer';
import { MODES } from '../../shell/modes';
import { PhoneDrawer } from '../../shell/PhoneDrawer';
import {
  closeRequest,
  liveWatchers,
  stubCloseWatcher,
} from '../../shell/__tests__/closeWatcherStub';
import { PhoneConversations } from '../PhoneConversations';
import type { Conversation } from '../useConversations';

const server = {
  rows: [] as Conversation[],
  searchStatus: 200,
  deleted: [] as string[],
  renamed: 0,
};

function conv(ID: string, Title: string, Status = 'active'): Conversation {
  return {
    ID,
    Title,
    TitleSet: true,
    IdentityID: 'op-1',
    Status,
    Model: 'm',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-12-23T10:00:00Z',
  };
}

beforeEach(() => {
  server.rows = [
    conv('a', 'Offerta quadri'),
    conv('b', 'Fattura'),
    conv('z', 'Vecchia', 'archived'),
  ];
  server.searchStatus = 200;
  server.deleted = [];
  server.renamed = 0;
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(input instanceof Request ? input.url : String(input), 'http://cockpit');
      const method = init?.method ?? 'GET';
      const json = (body: unknown, status = 200) =>
        Promise.resolve(new Response(JSON.stringify(body), { status }));
      if (url.pathname === '/api/conversations/search') {
        const query = url.searchParams.get('q') ?? '';
        const hits = server.rows
          .filter((row) => row.Title.toLowerCase().includes(query.toLowerCase()))
          .map((row) => ({ ConversationID: row.ID, Seq: 4, Content: row.Title }));
        return json(hits, server.searchStatus);
      }
      if (url.pathname.endsWith('/rename')) {
        server.renamed += 1;
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      if (method === 'DELETE') {
        server.deleted.push(url.pathname);
        return Promise.resolve(new Response(null, { status: 204 }));
      }
      if (url.pathname.endsWith('/bulk')) {
        const { ids } = JSON.parse(init?.body as string) as { ids: string[] };
        return json({ action: 'delete', succeeded: ids, failed: [] });
      }
      const archived = url.searchParams.get('archived') === 'true';
      return json(server.rows.filter((row) => archived || row.Status !== 'archived'));
    }),
  );
});

afterEach(() => {
  vi.unstubAllGlobals();
});

function mount() {
  const calls = { onSelect: vi.fn(), onOpenHit: vi.fn(), onDeleted: vi.fn(), onClose: vi.fn() };
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <Drawer open side="left" title="Aura" hideHeader onClose={calls.onClose}>
        <PhoneDrawer
          active="chat"
          modes={MODES}
          onSelect={() => undefined}
          onMore={() => undefined}
          onNew={() => undefined}
        >
          <PhoneConversations activeId="a" {...calls} />
        </PhoneDrawer>
      </Drawer>
    </QueryClientProvider>,
  );
  return calls;
}

const button = (name: string | RegExp) => screen.getByRole('button', { name });
const searchButton = () => button('Search conversations');
const field = () => screen.queryByRole('searchbox', { name: 'Search conversations' });
const pages = () => screen.queryByRole('navigation', { name: 'Modes' });
const row = (name: string) => screen.findByRole('button', { name });
const rowMenu = async (name: string) => {
  const item = (await row(name)).closest('li') as HTMLElement;
  return within(item).getByRole('button', { name: 'Conversation actions' });
};
const back = () => {
  act(() => {
    closeRequest();
  });
};
const escape = () => {
  fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' });
};

function openOptions() {
  fireEvent.keyDown(button('List options'), { key: 'Enter' });
}

function startSelecting() {
  openOptions();
  fireEvent.click(screen.getByRole('menuitem', { name: 'Select conversations' }));
}

function type(text: string) {
  fireEvent.click(searchButton());
  fireEvent.change(screen.getByRole('searchbox'), { target: { value: text } });
}

describe('PhoneConversations', () => {
  it('ends with More, search and New chat, in this order, and no other control', async () => {
    mount();
    await row('Fattura');
    const last = searchButton().parentElement ?? document.body;
    expect(
      within(last)
        .getAllByRole('button')
        .map((b) => b.getAttribute('aria-label') ?? b.textContent),
    ).toEqual(['More', 'Search conversations', 'New chat']);
    expect(field()).toBeNull();
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Select conversations' })).toBeNull();
  });

  it('shows and hides the archived ones from the options button', async () => {
    mount();
    await row('Fattura');
    expect(screen.queryByRole('button', { name: 'Vecchia' })).toBeNull();
    openOptions();
    fireEvent.click(screen.getByRole('menuitemcheckbox', { name: 'Show archived' }));
    expect(await row('Vecchia')).toBeTruthy();
    openOptions();
    fireEvent.click(screen.getByRole('menuitemcheckbox', { name: 'Show archived' }));
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Vecchia' })).toBeNull();
    });
  });

  it('opens a focused field, drops the pages while searching and opens a hit', async () => {
    const { onOpenHit } = mount();
    await row('Fattura');
    fireEvent.click(searchButton());
    expect(document.activeElement).toBe(field());
    expect(pages()).not.toBeNull();
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'fatt' } });
    expect(pages()).toBeNull();
    fireEvent.click(await row('Fattura'));
    expect(onOpenHit).toHaveBeenCalledWith('b', 4);
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: '' } });
    expect(pages()).not.toBeNull();
  });

  it('says so when nothing is found, and when the search fails', async () => {
    mount();
    await row('Fattura');
    type('zzz');
    expect(await screen.findByText('No matches')).toBeTruthy();
    server.searchStatus = 500;
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'yyy' } });
    expect(await screen.findByRole('alert')).toBeTruthy();
    expect(searchButton()).toBeTruthy();
  });

  it('keeps New chat, and nothing to select, with no conversation', async () => {
    server.rows = [];
    mount();
    expect(await screen.findByRole('heading', { name: 'Secondary chats' })).toBeTruthy();
    await waitFor(() => {
      expect(screen.queryByRole('status')).toBeNull();
    });
    expect(screen.queryByText('Start a run')).toBeNull();
    expect(button('New chat')).toBeTruthy();
    openOptions();
    expect(
      screen.getByRole('menuitem', { name: 'Select conversations' }).getAttribute('aria-disabled'),
    ).toBe('true');
  });

  it('puts the selection’s actions where the last row was', async () => {
    const { onDeleted } = mount();
    await row('Fattura');
    startSelecting();
    expect(screen.queryByRole('button', { name: 'New chat' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'More' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Search conversations' })).toBeNull();
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select Offerta quadri' }));
    expect(button('Archive')).toBeTruthy();
    fireEvent.click(button('Delete'));
    const question = screen.getByRole('dialog', { name: 'Delete 1 conversation?' });
    fireEvent.click(within(question).getByRole('button', { name: 'Delete permanently' }));
    await waitFor(() => {
      expect(onDeleted).toHaveBeenCalledWith('a');
    });
    expect(await screen.findByText('1 conversation deleted.')).toBeTruthy();
    expect(button('New chat')).toBeTruthy();
  });

  it('keeps focus in the drawer when a selection is left', async () => {
    mount();
    await row('Fattura');
    startSelecting();
    const leave = button('Cancel selection');
    leave.focus();
    fireEvent.click(leave);
    expect(document.activeElement).toBe(button('List options'));
  });

  it('asks before deleting the open conversation from its row, then says which', async () => {
    const { onDeleted } = mount();
    fireEvent.click(await rowMenu('Offerta quadri'));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Delete permanently' }));
    fireEvent.click(
      within(screen.getByRole('dialog', { name: 'Delete conversation?' })).getByRole('button', {
        name: 'Delete permanently',
      }),
    );
    await waitFor(() => {
      expect(onDeleted).toHaveBeenCalledWith('a');
    });
    expect(server.deleted).toEqual(['/api/conversations/a']);
  });

  it.each([
    ['Back', back],
    ['Escape', escape],
  ])('leaves a selection, then a search, then the drawer on %s', async (_name, request) => {
    stubCloseWatcher();
    const { onClose } = mount();
    await row('Fattura');
    type('fatt');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Offerta quadri' })).toBeNull();
    });
    await row('Fattura');
    startSelecting();
    expect(button('Cancel selection')).toBeTruthy();
    // The menu hands focus back a tick after it closes.
    await waitFor(() => {
      expect(document.activeElement).toBe(button('List options'));
    });
    request();
    expect(screen.queryByRole('button', { name: 'Cancel selection' })).toBeNull();
    expect(field()).not.toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    request();
    expect(field()).toBeNull();
    expect(pages()).not.toBeNull();
    expect(onClose).not.toHaveBeenCalled();
    expect(document.activeElement).toBe(searchButton());
    expect(liveWatchers()).toHaveLength(1);
    request();
    expect(onClose).toHaveBeenCalled();
  });

  it('cancels a rename on Escape and keeps the search open', async () => {
    mount();
    await row('Fattura');
    type('fatt');
    await waitFor(() => {
      expect(screen.queryByRole('button', { name: 'Offerta quadri' })).toBeNull();
    });
    fireEvent.click(await rowMenu('Fattura'));
    fireEvent.click(screen.getByRole('menuitem', { name: 'Rename' }));
    const input = screen.getByRole('textbox', { name: 'Conversation title' });
    fireEvent.change(input, { target: { value: 'Another title' } });
    fireEvent.keyDown(input, { key: 'Escape' });
    expect(screen.queryByRole('textbox', { name: 'Conversation title' })).toBeNull();
    expect(field()).not.toBeNull();
    await act(() => Promise.resolve());
    expect(server.renamed).toBe(0);
  });

  it('leaves a selection and an empty search on Escape from a page button', async () => {
    const { onClose } = mount();
    await row('Fattura');
    fireEvent.click(searchButton());
    startSelecting();
    screen.getByRole('button', { name: 'Chat' }).focus();
    escape();
    expect(screen.queryByRole('button', { name: 'Cancel selection' })).toBeNull();
    screen.getByRole('button', { name: 'Chat' }).focus();
    escape();
    expect(field()).toBeNull();
    expect(onClose).not.toHaveBeenCalled();
  });

  it('closes a row’s menu and the options menu before anything else', async () => {
    stubCloseWatcher();
    const { onClose } = mount();
    fireEvent.click(await rowMenu('Offerta quadri'));
    back();
    expect(screen.queryByRole('menu')).toBeNull();
    openOptions();
    back();
    expect(screen.queryByRole('menu')).toBeNull();
    expect(screen.getByRole('dialog', { name: 'Aura' })).toBeTruthy();
    expect(onClose).not.toHaveBeenCalled();
  });
});

describe('PhoneConversations — the main chat', () => {
  it('stands first in the drawer, under its name, over the heading, with no menu', async () => {
    server.rows = [{ ...conv('m', 'Aura'), Kind: 'main' }, ...server.rows];
    const { onSelect } = mount();
    const main = await screen.findByRole('button', { name: 'Main chat' });
    const others = screen.getByRole('heading', { name: 'Secondary chats' });
    expect(main.compareDocumentPosition(others) & Node.DOCUMENT_POSITION_FOLLOWING).not.toBe(0);
    expect(screen.getAllByRole('button', { name: 'Conversation actions' })).toHaveLength(2);
    // The drawer's last row keeps the one way to a new chat: the heading has no +.
    expect(screen.getAllByRole('button', { name: 'New chat' })).toHaveLength(1);
    fireEvent.click(main);
    expect(onSelect).toHaveBeenCalledWith('m');
  });
});
