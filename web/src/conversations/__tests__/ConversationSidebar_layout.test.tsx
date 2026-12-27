import { afterEach, describe, expect, it, vi } from 'vitest';
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { ConversationSidebar } from '../ConversationSidebar';
import type { Conversation } from '../useConversations';

function conv(ID: string, Title: string, Kind: 'chat' | 'main' = 'chat'): Conversation {
  return {
    ID,
    Title,
    TitleSet: true,
    IdentityID: 'op-1',
    Status: 'active',
    Kind,
    Model: 'm',
    TotalInputTokens: 0,
    TotalOutputTokens: 0,
    TotalCachedTokens: 0,
    TotalCostUSD: 0,
    CreatedAt: '2026-06-17T10:00:00Z',
  };
}

const MAIN = conv('c-main', 'Aura', 'main');
const ROWS = [conv('c-recent', 'Latest run'), conv('c-older', 'Older run')];

function mount(rows: readonly Conversation[] = [MAIN, ...ROWS], hit = 'c-main') {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input);
      const hits = [{ ConversationID: hit, Seq: 3, Content: 'a meteo note', Similarity: 1 }];
      return Promise.resolve(
        new Response(JSON.stringify(url.includes('/search') ? hits : rows), { status: 200 }),
      );
    }),
  );
  const calls = { onSelect: vi.fn(), onOpenHit: vi.fn(), onNew: vi.fn() };
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <ConversationSidebar activeId="" {...calls} />
    </QueryClientProvider>,
  );
  return calls;
}

const button = (name: string) => screen.getByRole('button', { name });
const openMenu = () => {
  fireEvent.keyDown(button('List options'), { key: 'Enter' });
};

afterEach(async () => {
  vi.unstubAllGlobals();
  localStorage.clear();
  await i18n.changeLanguage('en');
});

describe('ConversationSidebar — the layout', () => {
  it('reads from the top: search and its menu, the main chat, the heading and +, a flat list', async () => {
    const { onSelect, onNew } = mount();
    const main = await screen.findByRole('button', { name: 'Main chat' });
    const order = [
      screen.getByRole('searchbox', { name: 'Search conversations' }),
      button('List options'),
      main,
      screen.getByRole('heading', { name: 'Secondary chats' }),
      button('Secondary chats'),
      button('New chat'),
      button('Latest run'),
      button('Older run'),
    ];
    const inOrder = [...document.querySelectorAll('*')].filter((node) =>
      order.includes(node as HTMLElement),
    );
    expect(inOrder).toEqual(order);
    expect(screen.getAllByRole('heading')).toHaveLength(1);
    expect(screen.queryByRole('checkbox')).toBeNull();
    expect(screen.queryByRole('button', { name: 'Select conversations' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Aura' })).toBeNull();
    fireEvent.click(main);
    expect(onSelect).toHaveBeenCalledWith('c-main');
    fireEvent.click(button('New chat'));
    expect(onNew).toHaveBeenCalledOnce();
  });

  it('gives the main chat no menu and no checkbox, and keeps the two options in the menu', async () => {
    mount();
    await screen.findByRole('button', { name: 'Main chat' });
    expect(screen.getAllByRole('button', { name: 'Conversation actions' })).toHaveLength(2);
    openMenu();
    // Without a colour a border is drawn in the text's: white on the dark theme.
    expect(screen.getByRole('menu').className).toContain('border-border');
    expect(screen.getByRole('menuitemcheckbox', { name: 'Show archived' })).toBeTruthy();
    fireEvent.click(screen.getByRole('menuitem', { name: 'Select conversations' }));
    expect(screen.getAllByRole('checkbox', { name: /run/ })).toHaveLength(2);
    expect(screen.queryByRole('checkbox', { name: /Main chat/ })).toBeNull();
    fireEvent.click(button('Cancel selection'));
    await waitFor(() => {
      expect(document.activeElement).toBe(button('List options'));
    });
  });

  it('has only the heading when there is no other chat', async () => {
    mount([MAIN]);
    await screen.findByRole('button', { name: 'Main chat' });
    expect(screen.getByRole('heading', { name: 'Secondary chats' })).toBeTruthy();
    expect(screen.queryByText('Start a run')).toBeNull();
    openMenu();
    expect(
      screen.getByRole('menuitem', { name: 'Select conversations' }).getAttribute('aria-disabled'),
    ).toBe('true');
  });

  it('gives the results the place of both parts, the main chat among them by its name', async () => {
    const { onOpenHit } = mount();
    await screen.findByRole('button', { name: 'Main chat' });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search conversations' }), {
      target: { value: 'meteo' },
    });
    await screen.findByText('meteo');
    expect(screen.queryByRole('heading')).toBeNull();
    expect(screen.queryByRole('button', { name: 'New chat' })).toBeNull();
    expect(screen.getAllByRole('button', { name: 'Main chat' })).toHaveLength(1);
    fireEvent.click(button('Main chat'));
    expect(onOpenHit).toHaveBeenCalledWith('c-main', 3);
  });

  it('folds the secondary chats at a click on their heading, and remembers it', async () => {
    mount();
    await screen.findByRole('button', { name: 'Latest run' });
    const heading = () => screen.getByRole('button', { name: 'Secondary chats' });
    expect(heading().getAttribute('aria-expanded')).toBe('true');
    fireEvent.click(heading());
    expect(heading().getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('button', { name: 'Latest run' })).toBeNull();
    expect(button('New chat')).toBeTruthy();
    cleanup();
    mount();
    await screen.findByRole('button', { name: 'Main chat' });
    expect(heading().getAttribute('aria-expanded')).toBe('false');
    expect(screen.queryByRole('button', { name: 'Latest run' })).toBeNull();
    fireEvent.click(heading());
    expect(await screen.findByRole('button', { name: 'Latest run' })).toBeTruthy();
  });

  const TELEGRAM = { ...conv('c-tg', 'Offerta quadri'), Channel: 'telegram' as const };

  it('shows a linked Telegram chat under Channels, by the channel’s name', async () => {
    mount([MAIN, ...ROWS, { ...TELEGRAM, ChannelAccount: 'Dana' }]);
    const row = await screen.findByRole('button', { name: 'Telegram' });
    const order = [
      button('Main chat'),
      screen.getByRole('heading', { name: 'Channels' }),
      row,
      screen.getByRole('heading', { name: 'Secondary chats' }),
      button('Latest run'),
    ];
    const inOrder = [...document.querySelectorAll('*')].filter((node) =>
      order.includes(node as HTMLElement),
    );
    expect(inOrder).toEqual(order);
    expect(screen.queryByRole('button', { name: 'Offerta quadri' })).toBeNull();
    expect(screen.getAllByRole('button', { name: 'Conversation actions' })).toHaveLength(3);
    fireEvent.click(button('Channels'));
    expect(screen.queryByRole('button', { name: 'Telegram' })).toBeNull();
    expect(button('Latest run')).toBeTruthy();
  });

  it('tells two Telegram accounts apart by their names', async () => {
    mount([
      MAIN,
      { ...TELEGRAM, ChannelAccount: 'Dana' },
      { ...TELEGRAM, ID: 'c-tg2', ChannelAccount: '@lee_k' },
    ]);
    expect(await screen.findByRole('button', { name: 'Telegram · Dana' })).toBeTruthy();
    expect(button('Telegram · @lee_k')).toBeTruthy();
  });

  it('has no Channels without a channel chat', async () => {
    mount();
    await screen.findByRole('button', { name: 'Latest run' });
    expect(screen.queryByRole('heading', { name: 'Channels' })).toBeNull();
  });

  it('gives each row its time of last use, in full for a screen reader', async () => {
    const at = new Date(Date.now() - 3_660_000).toISOString();
    mount([
      { ...MAIN, LastActiveAt: at },
      { ...conv('c-recent', 'Latest run'), LastActiveAt: at },
    ]);
    const main = await screen.findByRole('button', { name: 'Main chat' });
    const full = new Intl.DateTimeFormat('en', { dateStyle: 'full', timeStyle: 'short' }).format(
      new Date(at),
    );
    for (const row of [main, button('Latest run')]) {
      const described = row.getAttribute('aria-describedby') ?? '';
      expect(document.getElementById(described)?.textContent).toBe(full);
    }
    expect(screen.getAllByText('1h')).toHaveLength(2);
  });

  const openActions = (row: string) => {
    const item = screen.getByRole('button', { name: row }).closest('li');
    if (item === null) throw new Error(`no row ${row}`);
    fireEvent.click(within(item).getByRole('button', { name: 'Conversation actions' }));
    return screen.getByRole('menu');
  };

  it('offers no rename on the Telegram row, whose title is not shown', async () => {
    mount([MAIN, TELEGRAM]);
    fireEvent.doubleClick(await screen.findByRole('button', { name: 'Telegram' }));
    expect(screen.queryByRole('textbox', { name: 'Conversation title' })).toBeNull();
    const menu = openActions('Telegram');
    expect(within(menu).queryByRole('menuitem', { name: 'Rename' })).toBeNull();
    expect(within(menu).getByRole('menuitem', { name: 'Archive' })).toBeTruthy();
    fireEvent.click(within(menu).getByRole('menuitem', { name: 'Delete permanently' }));
    expect((await screen.findByRole('dialog')).textContent).toContain('"Telegram"');
  });

  it('selects among the secondary chats alone, under their heading', async () => {
    mount([MAIN, TELEGRAM, ...ROWS]);
    await screen.findByRole('button', { name: 'Telegram' });
    openMenu();
    fireEvent.click(screen.getByRole('menuitem', { name: 'Select conversations' }));
    const all = screen.getByRole('checkbox', { name: 'Select all listed conversations' });
    const order = [screen.getByRole('heading', { name: 'Secondary chats' }), all];
    const inOrder = [...document.querySelectorAll('*')].filter((node) =>
      order.includes(node as HTMLElement),
    );
    expect(inOrder).toEqual(order);
    expect(screen.queryByRole('checkbox', { name: /Telegram|Offerta/ })).toBeNull();
    expect(button('Telegram')).toBeTruthy();
    fireEvent.click(all);
    expect(screen.getByText('2 selected')).toBeTruthy();
  });

  it('has nothing to select when the only other chat is Telegram’s', async () => {
    mount([MAIN, TELEGRAM]);
    await screen.findByRole('button', { name: 'Telegram' });
    openMenu();
    expect(
      screen.getByRole('menuitem', { name: 'Select conversations' }).getAttribute('aria-disabled'),
    ).toBe('true');
  });

  it('shows one Telegram hit once, under the channel’s name', async () => {
    mount([MAIN, { ...TELEGRAM, ID: 'c-main-tg', ChannelAccount: 'Dana' }], 'c-main-tg');
    await screen.findByRole('button', { name: 'Telegram' });
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search conversations' }), {
      target: { value: 'meteo' },
    });
    await screen.findByText('meteo');
    expect(screen.getAllByRole('button', { name: /^Telegram/ })).toHaveLength(1);
    expect(button('Telegram')).toBeTruthy();
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    mount();
    expect(await screen.findByRole('button', { name: 'Chat principale' })).toBeTruthy();
    expect(screen.getByRole('heading', { name: 'Chat secondarie' })).toBeTruthy();
    expect(button('Nuova chat')).toBeTruthy();
  });
});
