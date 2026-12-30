import { act, fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { answering, held, server, settle, talk } from '../../__tests__/mainChatHarness';
import {
  MAIL,
  CAL,
  NEXT_LOOK,
  offered,
  serve,
  chat,
  button,
  find,
  list,
  fold,
  comeBack,
  setUpOffers,
} from './offersHarness';

// One line after a message of theirs, until the next look.

/** What the server holds of a message sent now, a moment after the look, and of its answer. */
const stored = (asked: string, answered?: string) => [
  { seq: 5, role: 'user' as const, content: asked, createdAt: '2026-12-27T15:00:01Z' },
  ...(answered === undefined
    ? []
    : [
        {
          seq: 6,
          role: 'assistant' as const,
          content: answered,
          createdAt: '2026-12-27T15:00:02Z',
        },
      ]),
];

describe('the offers once the person has written', () => {
  setUpOffers();

  it('fold after a message of the person, and open and close again', async () => {
    serve();
    const view = chat();
    await find(MAIL.title);
    expect(fold()).toBeNull();
    view.send('una domanda');
    await screen.findByText('Fatto.');
    expect(list()).toBeNull();
    expect(screen.queryByText('Oggi partirei da qui.')).toBeNull();
    const folded = button('3 proposte per oggi');
    expect(folded).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(folded);
    expect(folded).toHaveAttribute('aria-expanded', 'true');
    expect(folded).toHaveAttribute(
      'aria-controls',
      screen.getByRole('list', { name: 'Suggerimenti' }).id,
    );
    fireEvent.click(folded);
    expect(list()).toBeNull();
  });

  it('stay folded at the next opening, on this device or another, until the next look', async () => {
    // The person wrote at 9:00, after the look of 8:00.
    const look = serve({ read: offered([MAIL], '2026-12-27T08:00:00Z') });
    chat();
    expect(await screen.findByRole('button', { name: '1 proposta per oggi' })).toBeInTheDocument();
    expect(list()).toBeNull();
    look.read = offered([CAL], NEXT_LOOK);
    await comeBack();
    expect(fold()).toBeNull();
    expect(screen.getByText('Oggi partirei da qui.')).toBeInTheDocument();
    expect(screen.getByText(CAL.title)).toBeInTheDocument();
  });

  it('do not fold for what arrives by itself', async () => {
    server.turns = [...talk(3), { seq: 4, role: 'assistant', content: 'innaffia il basilico' }];
    // Looked at 9:00: the person's last message is not after it, whatever came since.
    serve({ read: offered([MAIL], '2026-12-27T09:00:00Z') });
    chat();
    await find('innaffia il basilico');
    expect(await find(MAIL.title)).toBeInTheDocument();
    expect(fold()).toBeNull();
  });

  // The history is read again a second after an answer, and the message on screen takes the time the
  // server stored it at, which is not the device's.
  it('stay open, once opened, when the answer ends and the history is read again', async () => {
    const run = held();
    server.runs = [run.answer];
    serve();
    const view = chat();
    await find(MAIL.title);
    view.send('una domanda');
    await screen.findByRole('button', { name: '3 proposte per oggi' });
    fireEvent.click(button('3 proposte per oggi'));
    server.turns = [...talk(4), ...stored('una domanda', 'Fatto.')];
    await act(async () => {
      run.give(answering('Fatto.', 5, 6));
      await Promise.resolve();
    });
    await screen.findByText('Fatto.');
    await settle(1300);
    expect(server.asked).toContain('?from=1');
    expect(list()).not.toBeNull();
    expect(button('3 proposte per oggi')).toHaveAttribute('aria-expanded', 'true');

    // The next message of theirs folds them again.
    server.runs = [answering('Anche.', 7, 8)];
    view.send('e poi?');
    await screen.findByText('Anche.');
    expect(list()).toBeNull();
    expect(button('3 proposte per oggi')).toHaveAttribute('aria-expanded', 'false');
  });

  it('stay open in a page reloaded while the answer runs', async () => {
    server.turns = [...talk(4), ...stored('una domanda')];
    server.live = 'run-1';
    const run = held();
    serve();
    const rest = globalThis.fetch;
    vi.stubGlobal('fetch', (input: string, init?: RequestInit) =>
      input === '/agent/runs/run-1/events' ? run.answer() : rest(input, init),
    );
    chat();
    await screen.findByRole('button', { name: '3 proposte per oggi' });
    await settle();
    fireEvent.click(button('3 proposte per oggi'));
    server.turns = [...talk(4), ...stored('una domanda', 'Fatto.')];
    server.live = undefined;
    await act(async () => {
      run.give(answering('Fatto.', 5, 6));
      await Promise.resolve();
    });
    await screen.findByText('Fatto.');
    await settle(1300);
    expect(list()).not.toBeNull();
  });

  it('write their one line in a size that follows the reader’s', async () => {
    serve({ read: offered([MAIL], '2026-12-27T08:00:00Z') });
    chat();
    const line = await screen.findByRole('button', { name: '1 proposta per oggi' });
    expect(line).toHaveClass('text-[0.9375rem]');
    expect(line).not.toHaveClass('text-[13px]');
  });
});
