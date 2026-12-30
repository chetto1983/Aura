import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { onlineManager } from '@tanstack/react-query';
import { describe, expect, it } from 'vitest';
import i18n from '../../../i18n/i18n';
import { MAIN, server, settle, scrollTo, talk, thread } from '../../__tests__/mainChatHarness';
import {
  MAIL,
  CAL,
  ODD,
  LOOKED,
  json,
  offered,
  serve,
  chat,
  at,
  button,
  find,
  notNow,
  nth,
  list,
  starters,
  fold,
  box,
  comeBack,
  setUpOffers,
} from './offersHarness';

// Where the offers stand, what they show, and when they are read.

describe('the offers in the main chat', () => {
  setUpOffers();

  it('stand under the last message, each with its words, in keyboard order', async () => {
    const look = serve();
    chat();
    expect(await find(MAIL.title)).toBeInTheDocument();
    const line = screen.getByText('Oggi partirei da qui.');
    expect(
      screen.getByText('turn 4').compareDocumentPosition(line) & Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    const rows = within(screen.getByRole('list', { name: 'Suggerimenti' })).getAllByRole(
      'listitem',
    );
    expect(rows).toHaveLength(3);
    for (const [index, item] of [MAIL, CAL, ODD].entries()) {
      const element = at(rows, index);
      const row = within(element);
      expect(row.getByText(item.title)).toBeInTheDocument();
      expect(row.getByText(item.reason)).toBeInTheDocument();
      expect(row.getAllByRole('button').map((b) => b.textContent)).toEqual([
        item.button,
        'Non ora',
      ]);
      expect(row.getByRole('button', { name: 'Non ora' })).toHaveAccessibleDescription(item.title);
      // An icon it does not know is still drawn.
      expect(element.querySelector('svg')).not.toBeNull();
    }
    expect(starters()).toBeNull();
    expect(look.reads).toBe(1);
  });

  // Aura's figure is in the chat's bar already.
  it.each([
    ['a chat with messages', 4],
    ['an empty one', 0],
  ])('draw Aura nowhere in %s, with offers and with none', async (_name, turns) => {
    server.turns = talk(turns);
    serve();
    const { page } = chat();
    await find(MAIL.title);
    expect(page.querySelector('img, video, canvas')).toBeNull();
    for (const left of [2, 1, 0]) {
      fireEvent.click(nth(0));
      await waitFor(() => {
        expect(notNow()).toHaveLength(left);
      });
    }
    expect(page.querySelector('img, video, canvas')).toBeNull();
  });

  it('speak English too', async () => {
    await i18n.changeLanguage('en');
    serve();
    chat();
    expect(await find('Today I would start here.')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'Not now' })).toHaveLength(3);
  });

  it.each([
    ['another chat', { mainChat: false }],
    ['a new one', { threadId: '', mainChat: false }],
    ['a chat not known yet', { mainChat: 'unknown' as const }],
  ])('are not asked for in %s, which has no starters either', async (_name, props) => {
    server.turns = [];
    const look = serve();
    chat(props);
    await settle();
    expect(look.reads).toBe(0);
    expect(screen.queryByRole('heading')).toBeNull();
    expect(list()).toBeNull();
    expect(starters()).toBeNull();
  });

  it.each([
    ['none', 200],
    ['an error', 503],
  ])('leave the four starters to an empty main chat on %s', async (_name, status) => {
    server.turns = [];
    serve({ read: () => Promise.resolve(json({ items: [] }, status)) });
    const { draft } = chat();
    await screen.findByRole('button', { name: 'Cerca un argomento' });
    for (const name of ['Analizza un file', 'Crea un documento', "Automatizza un'attività"])
      expect(button(name)).toBeInTheDocument();
    fireEvent.click(button('Cerca un argomento'));
    expect(draft).toHaveBeenCalledWith('Cerca [argomento] e confronta le fonti più affidabili.');
  });

  it('show nothing at all in a chat with messages and none to show', async () => {
    const look = serve({ read: offered([]) });
    chat();
    await find('turn 4');
    await settle();
    expect(look.reads).toBe(1);
    expect(starters()).toBeNull();
    expect(screen.queryByText('Oggi partirei da qui.')).toBeNull();
    expect(fold()).toBeNull();
  });

  it('show the starters to who opens an empty one offline', async () => {
    server.turns = [];
    onlineManager.setOnline(false);
    serve({ read: () => Promise.reject(new TypeError('Failed to fetch')) });
    chat();
    expect(await screen.findByRole('button', { name: 'Cerca un argomento' })).toBeInTheDocument();
  });

  it('give up on an empty chat after a second, and do not change what it shows', async () => {
    server.turns = [];
    let answer: (response: Response) => void = () => undefined;
    serve({ read: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await settle();
    expect(starters()).toBeNull();
    await screen.findByRole('button', { name: 'Cerca un argomento' }, { timeout: 2000 });
    answer(json({ items: [MAIL], lookedAt: LOOKED }));
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(starters()).toBeInTheDocument();
  });

  it('arriving late move neither the reader, the draft nor the focus', async () => {
    server.turns = talk(10);
    let answer: (response: Response) => void = () => undefined;
    serve({ read: () => new Promise((resolve) => (answer = resolve)) });
    chat();
    await find('turn 10');
    await settle(1200);
    scrollTo(200);
    box().focus();
    fireEvent.change(box(), { target: { value: 'mezza frase' } });
    await act(async () => {
      answer(json({ items: [MAIL], lookedAt: LOOKED }));
      await Promise.resolve();
    });
    await find(MAIL.title);
    await settle();
    expect(thread().scrollTop).toBe(200);
    expect(box().value).toBe('mezza frase');
    expect(box()).toHaveFocus();
  });

  it('are asked again when the person comes back, with what changed elsewhere', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    look.read = offered([CAL]);
    await comeBack();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    expect(screen.getByText(CAL.title)).toBeInTheDocument();
    look.read = offered([]);
    await comeBack();
    expect(screen.queryByText('Oggi partirei da qui.')).toBeNull();
  });

  it('stay as they are when the next read fails', async () => {
    const look = serve();
    chat();
    await find(MAIL.title);
    look.read = () => Promise.resolve(json({}, 500));
    await comeBack();
    expect(look.reads).toBe(2);
    expect(screen.getByText(MAIL.title)).toBeInTheDocument();
  });

  it('are not beside old messages', async () => {
    server.turns = talk(40);
    serve();
    chat({ mainChat: true, openAt: { threadId: MAIN, seq: 5, nonce: 1 } });
    await find('turn 5');
    await settle();
    expect(screen.queryByText(MAIL.title)).toBeNull();
    fireEvent.click(button(i18n.t('chat.backToLatest')));
    expect(await find(MAIL.title)).toBeInTheDocument();
  });
});
