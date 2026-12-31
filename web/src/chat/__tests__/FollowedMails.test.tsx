import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, cleanup, fireEvent, screen } from '@testing-library/react';
import { onlineManager } from '@tanstack/react-query';
import type { MailFollow } from '../../activity/followsApi';
import type { ToldMail } from '../../activity/followWords';
import i18n from '../../i18n/i18n';
import { FOLLOW } from '../../test/activityServer';
import { readUnsent } from '../unsentText';
import {
  answering,
  held,
  MAIN,
  open,
  reset,
  server,
  settle,
  talk,
  type Turn,
} from './mainChatHarness';
import { row as card } from './approvalChatHarness';
import { jsonResponse } from './chatTestHarness';

// A message about a followed mail: its sentence, its choices while they are open, and what holds after.

const ROW: MailFollow = {
  ...FOLLOW,
  id: 42,
  state: 'expired',
  counterpart: 'Elena Conti',
  subject: 'Preventivo tetto',
  sent_on: '2026-12-28',
  remind_on: '2027-01-04',
};
const LATE: ToldMail = {
  id: 42,
  case: 'expired',
  own: true,
  who: 'Elena Conti',
  subject: 'Preventivo tetto',
  sent: '2026-12-28T10:00:00+01:00',
};
const REPLY: ToldMail = { ...LATE, case: 'answered', open: '/folder/12/345' };
const ASKS =
  'Elena Conti non ha ancora risposto alla tua mail Preventivo tetto di lunedì. Vuoi che prepari un sollecito?';
const STORED =
  '```quoted\nElena Conti non ha ancora risposto.\nVuoi che prepari un sollecito?\n```';

const told = (seq: number, ...follows: ToldMail[]): Turn => ({
  seq,
  role: 'assistant',
  content: STORED,
  record: true,
  follows,
});

async function show(
  turns: readonly Turn[],
  follows: MailFollow[] | number = [ROW],
  draftKey?: string,
) {
  server.turns = [...talk(2), ...turns];
  server.follows = follows;
  const view = open(undefined, undefined, draftKey);
  await screen.findByText('turn 1');
  await settle();
  return view;
}

const bubbles = () =>
  [...document.querySelectorAll<HTMLElement>('[data-message-role="assistant"] .aura-bubble')].slice(
    1,
  );
const buttons = (bubble = bubbles()[0]) =>
  bubble === undefined
    ? []
    : [...bubble.querySelectorAll('button, a')].map((button) => button.textContent);
const press = (name: RegExp) => {
  fireEvent.click(screen.getByRole('button', { name }));
};
const answers = () => server.sent.filter(({ url }) => url.startsWith('/api/mail-follows'));
const messages = () => server.sent.filter(({ url }) => url === '/agent/run');

beforeEach(async () => {
  reset();
  vi.useFakeTimers({ toFake: ['Date'], now: new Date('2026-12-30T12:00:00+01:00') });
  await i18n.changeLanguage('it');
});

afterEach(async () => {
  cleanup();
  onlineManager.setOnline(true);
  vi.useRealTimers();
  vi.unstubAllGlobals();
  localStorage.clear();
  await i18n.changeLanguage('en');
});

describe('a message about a followed mail', () => {
  it('says what happened and offers the choices, the first one filled', async () => {
    await show([told(3, LATE)]);
    const [bubble] = bubbles();
    expect(bubble?.querySelector('p')).toHaveTextContent(ASKS);
    expect(bubble?.querySelector('.font-bold')).toHaveTextContent(/^Preventivo tetto$/);
    expect(buttons()).toEqual([
      'Prepara il sollecito',
      'Ricordamelo tra 3 giorni',
      'Non serve più',
    ]);
    expect(screen.getByRole('button', { name: /^Prepara/ })).toHaveClass('bg-accent');
    expect(screen.getByRole('button', { name: /^Non serve/ })).not.toHaveClass('bg-accent');
    expect(screen.queryByText(/Elena Conti non ha ancora risposto\./)).toBeNull();
  });

  it.each([
    ['answered', 'Elena Conti ha risposto alla tua mail Preventivo tetto.'],
    ['undelivered', 'La tua mail Preventivo tetto a Elena Conti non risulta consegnata.'],
  ] as const)('opens the mail that was %s inside Aura', async (state, words) => {
    await show([told(3, { ...REPLY, case: state })], [{ ...ROW, state }]);
    expect(bubbles()[0]).toHaveTextContent(words);
    expect(buttons()).toEqual(['Apri la mail', 'Continua a seguirla']);
    const link = screen.getByRole('link', { name: 'Apri la mail: Preventivo tetto, Elena Conti' });
    expect(link).toHaveAttribute('href', '/mail/folder/12/345');
    expect(link).toHaveClass('bg-accent');
  });

  it('has no "Apri la mail" for a message whose place is not known', async () => {
    const { open: _, ...lost } = REPLY;
    await show([told(3, lost)], [{ ...ROW, state: 'answered' }]);
    expect(buttons()).toEqual(['Continua a seguirla']);
  });

  it('is written in the language of the cockpit', async () => {
    await i18n.changeLanguage('en');
    await show([told(3, LATE)]);
    expect(bubbles()[0]).toHaveTextContent(
      "Elena Conti hasn't replied to your email Preventivo tetto from Monday yet. Shall I write a follow-up?",
    );
    expect(buttons()).toEqual(['Write a follow-up', 'Remind me in 3 days', 'No longer needed']);
  });

  it('gives each mail of one sweep a bubble and choices of its own', async () => {
    const other: ToldMail = { ...REPLY, id: 43, who: 'Bob', subject: 'Ordine' };
    const unread: ToldMail = { case: 'unread', provider: 'Gmail' };
    await show([told(3, LATE, other, unread)], [ROW, { ...ROW, id: 43, state: 'answered' }]);
    expect(bubbles()).toHaveLength(3);
    expect(bubbles().map((bubble) => buttons(bubble).length)).toEqual([3, 2, 0]);
    expect(bubbles()[2]).toHaveTextContent('Non riesco a leggere la tua posta Gmail.');
    press(/^Continua/);
    await settle();
    expect(answers()).toEqual([
      { url: '/api/mail-follows/43/answer', body: { action: 'continue' } },
    ]);
    expect(buttons(bubbles()[0])).toHaveLength(3);
  });

  it.each([
    '**grassetto** [link](http://evil.example)',
    '<img src=x onerror=alert(1)>',
    '````` ``` `',
    '# titolo\u00a0| a | b |',
    '{{who}} $t(activity.title) {who}',
    'مرحبا بالعالم',
    'x'.repeat(300),
  ])('shows the subject and the name %s as they are', async (words) => {
    await show([told(3, { ...LATE, subject: words, who: words })]);
    const [bubble] = bubbles();
    expect([...(bubble?.querySelectorAll('bdi') ?? [])].map((bdi) => bdi.textContent)).toEqual([
      words,
      words,
    ]);
    expect(bubble?.querySelectorAll('p a, p img, p code, p strong, p h1')).toHaveLength(0);
  });

  it('is drawn from its text when it carries nothing to draw', async () => {
    await show([{ ...told(3), follows: undefined }]);
    expect(bubbles()[0]).toHaveTextContent('Elena Conti non ha ancora risposto.');
    expect(buttons()).toEqual([]);
  });

  it('does not take the data of a message Aura did not write by herself', async () => {
    await show([{ ...told(3, LATE), record: false }]);
    expect(buttons()).toEqual([]);
  });
});

describe('the choices of a followed mail', () => {
  it.each([
    [/^Ricordamelo/, 'later', 'open', 'Te lo ricordo lunedì 4 gennaio.'],
    [/^Non serve più/, 'drop', 'dropped', 'Va bene, non la seguo più.'],
  ] as const)(
    '%s takes the buttons away and says what holds',
    async (name, action, state, line) => {
      server.chosen = state;
      await show([told(3, LATE)]);
      const button = screen.getByRole('button', { name });
      button.focus();
      fireEvent.click(button);
      fireEvent.click(button, { detail: 2 });
      await settle();
      expect(answers()).toEqual([{ url: '/api/mail-follows/42/answer', body: { action } }]);
      expect(buttons()).toEqual([]);
      expect(bubbles()[0]).toHaveTextContent(`${ASKS}${line}`);
      // Whoever chose by keyboard is not sent back to the top of the page.
      expect(screen.getByText(line)).toHaveFocus();
    },
  );

  it('say what holds for a reply still followed, also after a reload', async () => {
    await show([told(3, REPLY)], [{ ...ROW, state: 'answered' }]);
    press(/^Continua a seguirla/);
    await settle();
    const line = 'La seguo ancora. Se non arriva altro te lo dico lunedì 4 gennaio.';
    expect(screen.getByText(line)).toBeInTheDocument();
    cleanup();
    await show([told(3, REPLY)], server.follows);
    expect(screen.getByText(line)).toBeInTheDocument();
    expect(buttons()).toEqual([]);
  });

  it('wait for the list to be read again when the message arrives in an open chat', async () => {
    const { client } = await show([]);
    client.setQueryData(['mail-follows'], [{ ...ROW, state: 'open' }]);
    const read = held(() => Promise.resolve(jsonResponse([ROW])));
    server.followReads = [read.answer];
    server.turns = [...server.turns, told(3, LATE)];
    fireEvent(document, new Event('visibilitychange'));
    await screen.findByText(/non ha ancora risposto/);
    // The list read before the message still says that the mail is followed.
    expect(bubbles()[0]?.textContent).toBe(ASKS);
    read.give();
    await settle();
    expect(buttons()).toHaveLength(3);
  });

  it('go when the choice is made elsewhere while the message is on screen', async () => {
    const { client } = await show([told(3, LATE)]);
    expect(buttons()).toHaveLength(3);
    server.follows = [{ ...ROW, state: 'dropped' }];
    await act(() => client.invalidateQueries({ queryKey: ['mail-follows'] }));
    await settle();
    expect(buttons()).toEqual([]);
    expect(screen.getByText('Va bene, non la seguo più.')).toBeInTheDocument();
  });

  it.each([
    ['the server keeps no follow-ups', 503],
    ['the read fails', 500],
    ['the row was forgotten', []],
    ['someone answered after all', [{ ...ROW, state: 'answered' as const }]],
  ])('are not there, and nothing is claimed, when %s', async (_why, follows) => {
    await show([told(3, LATE)], follows);
    expect(buttons()).toEqual([]);
    expect(bubbles()[0]?.textContent).toBe(ASKS);
  });

  it.each([
    [500, 'La scelta non è stata salvata. Riprova.'],
    [409, 'Nel frattempo è cambiato qualcosa: questa scelta non vale più.'],
  ])('stay after a refusal %i, which is said', async (status, words) => {
    server.answerStatus = status;
    await show([told(3, LATE)]);
    press(/^Non serve più/);
    await settle();
    expect(screen.getByRole('alert')).toHaveTextContent(words);
    expect(buttons()).toHaveLength(3);
  });

  it('are on the last message about the mail alone', async () => {
    await show(
      [told(3, LATE), told(4, LATE, { ...LATE, id: 43 }, LATE)],
      [ROW, { ...ROW, id: 43 }],
    );
    expect(bubbles().map((bubble) => buttons(bubble).length)).toEqual([0, 0, 3, 3]);
    expect(bubbles()[0]?.textContent).toBe(ASKS);
  });

  it('are not offered beside an old part of the chat, which does not hold what came after', async () => {
    server.turns = [...talk(2), told(3, LATE), ...talk(60).slice(3)];
    server.follows = [ROW];
    open({ mainChat: true, openAt: { threadId: MAIN, seq: 3, nonce: 1 } });
    await screen.findByText(/non ha ancora risposto/);
    await settle();
    expect(screen.queryByRole('button', { name: /^Prepara/ })).toBeNull();
  });

  it('tell two mails that read alike apart', async () => {
    await show([told(3, LATE, { ...LATE, id: 43 })], [ROW, { ...ROW, id: 43 }]);
    expect(
      screen.getByRole('button', { name: 'Non serve più: Preventivo tetto, Elena Conti (n. 43)' }),
    ).toBeInTheDocument();
  });
});

describe('"Prepara il sollecito" in the chat', () => {
  it("sends the person's message at once and only once, and the choices stay", async () => {
    server.runs = [answering('Fatto.', 4, 5)];
    await show([told(3, LATE)]);
    const button = screen.getByRole('button', { name: /^Prepara/ });
    fireEvent.click(button, { detail: 1 });
    fireEvent.click(button, { detail: 2 });
    await screen.findByText('Fatto.');
    expect(messages()).toHaveLength(1);
    expect(JSON.stringify(messages()[0]?.body)).toContain(
      'Prepara il sollecito per la mail «Preventivo tetto».',
    );
    expect(buttons()).toHaveLength(3);
  });

  it('cannot be asked again while Aura prepares it', async () => {
    const turn = held(answering('Fatto.', 4, 5));
    server.runs = [turn.answer];
    await show([told(3, LATE)]);
    press(/^Prepara/);
    await settle();
    expect(messages()).toHaveLength(1);
    expect(screen.getByRole('button', { name: /^Prepara/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Non serve/ })).toBeEnabled();
    turn.give();
    await screen.findByText('Fatto.');
    await settle();
    expect(screen.getByRole('button', { name: /^Prepara/ })).toBeEnabled();
  });

  it('sends nothing for a mail that moved on since it was drawn', async () => {
    await show([told(3, LATE)]);
    server.follows = [{ ...ROW, state: 'open' }];
    press(/^Prepara/);
    await settle();
    expect(messages()).toHaveLength(0);
    expect(screen.getByText('Te lo ricordo lunedì 4 gennaio.')).toBeInTheDocument();
  });

  it('prepares a message for a mail that is not known to be theirs', async () => {
    server.runs = [answering('Fatto.', 4, 5)];
    await show([told(3, { ...LATE, own: undefined })]);
    expect(bubbles()[0]).toHaveTextContent('Elena Conti non ti ha ancora scritto dopo la mail');
    expect(buttons()[0]).toBe('Prepara il messaggio');
    press(/^Prepara il messaggio/);
    await screen.findByText('Fatto.');
    expect(JSON.stringify(messages()[0]?.body)).toContain(
      'Prepara il messaggio per la mail «Preventivo tetto».',
    );
  });

  it('says that the mail could not be read again, and sends nothing', async () => {
    server.runs = [answering('Fatto.', 4, 5)];
    await show([told(3, LATE)]);
    server.follows = 500;
    press(/^Prepara/);
    await settle();
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Non riesco a controllare questa mail adesso. Riprova.',
    );
    expect(messages()).toHaveLength(0);
    expect(buttons()).toHaveLength(3);
    server.follows = [ROW];
    press(/^Prepara/);
    await screen.findByText('Fatto.');
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('goes to no other chat when the person has left this one', async () => {
    const view = await show([told(3, LATE)], [ROW], MAIN);
    const list = held();
    server.followReads = [list.answer];
    press(/^Prepara/);
    view.show({ threadId: 'other', mainChat: false }, 'other');
    await settle();
    list.give(() => Promise.resolve(new Response(JSON.stringify([ROW]), { status: 200 })));
    await settle();
    expect(messages()).toHaveLength(0);
    // As any text that did not go: in the box of the chat it was for.
    expect(readUnsent(MAIN)).toBe('Prepara il sollecito per la mail «Preventivo tetto».');
    expect(screen.getByRole('textbox')).toHaveValue('');
  });

  it('waits while a card waits for the person', async () => {
    server.approvals = [{ ...card('t1', 'Quale?'), conversation_id: MAIN }];
    await show([told(3, LATE)]);
    expect(screen.getByRole('button', { name: /^Prepara/ })).toBeDisabled();
    expect(screen.getByRole('button', { name: /^Non serve/ })).toBeEnabled();
  });
});

describe('with no network', () => {
  it.each([
    [/^Prepara/, 'Non riesco a controllare questa mail adesso. Riprova.'],
    [/^Ricordamelo/, 'La scelta non è stata salvata. Riprova.'],
    [/^Non serve più/, 'La scelta non è stata salvata. Riprova.'],
  ])('%s says so at once, and nothing leaves when it is back', async (name, words) => {
    await show([told(3, LATE)]);
    server.down = true;
    onlineManager.setOnline(false);
    press(name);
    await settle();
    expect(screen.getByRole('alert')).toHaveTextContent(words);
    expect(buttons()).toHaveLength(3);
    expect(screen.getByRole('button', { name })).toBeEnabled();
    server.down = false;
    act(() => {
      onlineManager.setOnline(true);
    });
    await settle();
    expect([...answers(), ...messages()]).toEqual([]);
    expect(buttons()).toHaveLength(3);
  });

  it('reads the followed mail again when it is back', async () => {
    await show([told(3, LATE)]);
    onlineManager.setOnline(false);
    server.follows = [{ ...ROW, state: 'dropped' }];
    act(() => {
      onlineManager.setOnline(true);
    });
    await settle();
    expect(screen.getByText('Va bene, non la seguo più.')).toBeInTheDocument();
  });
});

it.each(['mail_gone', 'account_gone'] as const)(
  'a mail told as %s has nothing under its sentence, though its row is there',
  async (gone) => {
    await show([told(3, { ...LATE, case: gone })], [{ ...ROW, state: 'dropped' }]);
    expect(bubbles()[0]?.querySelectorAll('p')).toHaveLength(1);
    expect(screen.queryByText('Va bene, non la seguo più.')).toBeNull();
  },
);

it('has its buttons, and says so, when Telegram could not be told', async () => {
  const note = 'Non sono riuscita ad avvisarti su Telegram.';
  await show([{ ...told(3, LATE), undelivered: 'Telegram' }]);
  expect(buttons()).toHaveLength(3);
  expect(bubbles().map((bubble) => bubble.textContent)).toEqual([expect.any(String), note]);
});

it('copies the sentence without its buttons', async () => {
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal(
    'navigator',
    Object.assign(Object.create(navigator) as object, { clipboard: { writeText } }),
  );
  await show([told(3, LATE, { ...REPLY, id: 43 })], [ROW]);
  const copies = screen.getAllByRole('button', { name: 'Copia' });
  fireEvent.click(copies.at(-1) ?? document.body);
  await settle();
  expect(writeText).toHaveBeenCalledWith(
    'Elena Conti non ha ancora risposto alla tua mail «Preventivo tetto» di lunedì. Vuoi che prepari un sollecito?\n\nElena Conti ha risposto alla tua mail «Preventivo tetto».',
  );
});
