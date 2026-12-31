import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { ComponentProps, ReactElement } from 'react';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { installMutationIdempotency } from '../../api/idempotency';
import { keepEdits } from '../messageEdits';
import type { Approval } from '../useApprovals';
import { gated, mail, MAIL_TOOL, withClient } from './approvalCardHarness';
import { ThreadCards } from './ThreadCards';

// A message corrected in its card (spec 2026-12-22 "edit before sending"). The server answers as
// internal/agui's approval routes do, after a delay, and the clock is the test's.

const ONCE = `gateway_scope:once:${MAIL_TOOL}`;
const LONG = `${'riga lunga\n'.repeat(1800)}fine`;

interface Answer {
  readonly status: number;
  readonly body: string;
}
const CONTINUE = { status: 200, body: '{"outcome":"continue","remaining":0}' };
const PENDING = { status: 200, body: '{"outcome":"pending","remaining":1}' };
const BUSY = { status: 409, body: 'conversation busy' };
const GONE = { status: 404, body: 'approval not found or already resolved' };
const refused = (reason: string, field: string) => ({
  status: 400,
  body: JSON.stringify({ error: 'the edit was refused', reason, field }),
});

interface Post {
  readonly token: string;
  readonly key: string | null;
  readonly body: Record<string, unknown>;
}
const server = {
  delay: 5,
  readDelay: 5,
  resolve: CONTINUE as Answer,
  read: undefined as Answer | undefined,
  body: 'Ciao,\r\nsaluti',
};
let posts: Post[] = [];
let reads: string[] = [];

beforeEach(async () => {
  await i18n.changeLanguage('en');
  vi.useFakeTimers();
  Object.assign(server, {
    delay: 5,
    readDelay: 5,
    resolve: CONTINUE,
    read: undefined,
    body: 'Ciao,\r\nsaluti',
  });
  posts = [];
  reads = [];
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: string, init?: RequestInit) => {
      const token = input.split('/').at(-2) ?? '';
      if (input.endsWith('/message')) {
        reads.push(token);
        const fields = [
          { name: 'subject', value: 'Offerta' },
          { name: 'body', value: server.body },
        ];
        const answer = server.read ?? { status: 200, body: JSON.stringify({ fields }) };
        await new Promise((resolve) => setTimeout(resolve, server.readDelay));
        return new Response(answer.body, { status: answer.status });
      }
      const body = JSON.parse(init?.body as string) as Post['body'];
      posts.push({ token, key: new Headers(init?.headers).get('Idempotency-Key'), body });
      const { status, body: text } = server.resolve;
      await new Promise((resolve) => setTimeout(resolve, server.delay));
      return new Response(text, { status });
    }),
  );
  installMutationIdempotency();
});
afterEach(() => {
  cleanup();
  keepEdits(new Set());
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

async function pass(ms: number) {
  await act(async () => {
    await vi.advanceTimersByTimeAsync(ms);
  });
}

type Lifecycle = Partial<ComponentProps<typeof ThreadCards>>;

/** Shows the rows past the pause of the card that opened; gives back how to list others. */
async function show(rows: readonly Approval[], lifecycle: Lifecycle = {}) {
  const ui = (next: readonly Approval[]) => (
    <ThreadCards approvals={next} callIds={['m1', 'm2', 'm3']} {...lifecycle} />
  );
  const shell = withClient(ui(rows)) as ReactElement<{ children: ReactElement }>;
  const view = render(shell);
  await pass(600);
  return {
    list: async (...next: readonly Approval[]) => {
      view.rerender({ ...shell, props: { ...shell.props, children: ui(next) } });
      await pass(0);
    },
    unmount: view.unmount,
  };
}

const lineAt = (index: number): HTMLElement => {
  const line = screen.getAllByRole('listitem')[index];
  if (line === undefined) throw new Error(`no line ${String(index)}`);
  return line;
};
const toggleOf = (index: number) =>
  within(lineAt(index)).getByRole('button', { name: /^Message to send/ });
const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });
const maybe = (name: string) => screen.queryByRole<HTMLButtonElement>('button', { name });
/** What the card calls the arguments these messages have. */
const LABELS: Readonly<Record<string, string>> = { subject: 'Subject', body: 'Text' };
const field = (name: string) => screen.getByLabelText<HTMLInputElement>(LABELS[name] ?? name);
const values = () => screen.getByTestId('approval-args');
async function press(name: string, ms = 10) {
  act(() => {
    button(name).click();
  });
  await pass(ms);
}
function write(name: string, text: string) {
  fireEvent.change(field(name), { target: { value: text } });
}
/** The subject corrected and saved, past the pause that follows. */
async function correct(subject = 'Offerta 2') {
  await press('Edit');
  write('subject', subject);
  await press('Save', 600);
}

describe('a message corrected in its card', () => {
  it('has a pencil only for a text it may change, and while it waits', async () => {
    const nothing = gated('m1', 'event: 7', { message: { fields: [], subject: '' } });
    const deletion = gated('m2', 'event: 7');
    const view = await show([nothing]);
    expect(button('Send')).toBeTruthy();
    expect(maybe('Edit')).toBeNull();
    view.unmount();
    const other = await show([deletion]);
    expect(maybe('Edit')).toBeNull();
    other.unmount();
    await show([mail('m3')]);
    expect(button('Edit').disabled).toBe(false);
    await press('Send');
    expect(maybe('Edit')).toBeNull();
    expect(reads).toEqual([]);
  });

  it('turns the declared texts into fields, in place, and sends the changed one alone', async () => {
    await show([mail('m1')]);
    await press('Edit');
    expect(reads).toEqual(['m1']);
    expect(field('subject').value).toBe('Offerta');
    expect(field('subject').tagName).toBe('INPUT');
    expect(field('body').value).toBe('Ciao,\nsaluti');
    expect(screen.queryByLabelText('to')).toBeNull();
    expect(within(values()).getByText('anna@x.test')).toBeTruthy();
    expect(maybe('Edit')).toBeNull();

    write('subject', 'Offerta 2');
    await press('Save', 600);
    expect(within(values()).getByText('Offerta 2')).toBeTruthy();
    expect(within(values()).getAllByText(/Edited/)).toHaveLength(1);
    expect(posts).toEqual([]);

    await press('Send');
    expect(posts.map(({ body }) => body)).toEqual([
      { action: 'accept', content: ONCE, edits: { subject: 'Offerta 2' } },
    ]);
    expect(within(values()).getByText('Offerta 2')).toBeTruthy();
    expect(screen.getAllByText('Sent').length).toBeGreaterThan(0);
  });

  it('a longer permission carries the correction, a refusal does not', async () => {
    const view = await show([mail('m1')]);
    await correct();
    fireEvent.keyDown(button('Other durations'), { key: 'Enter' });
    fireEvent.click(screen.getByRole('menuitem', { name: /in this conversation/ }));
    await pass(10);
    expect(posts[0]?.body).toMatchObject({
      content: `gateway_scope:session:${MAIL_TOOL}`,
      edits: { subject: 'Offerta 2' },
    });
    view.unmount();

    await show([mail('m2')]);
    await correct();
    await press("Don't send");
    expect(posts[1]?.body).toEqual({ action: 'decline' });
    // What was not sent is Aura's own text: the record never saw the other.
    expect(within(values()).queryByText('Offerta 2')).toBeNull();
  });

  it('fields opened and saved with nothing changed are a plain Send', async () => {
    await show([mail('m1')]);
    await press('Edit');
    write('subject', 'x');
    write('subject', 'Offerta');
    await press('Save', 600);
    expect(screen.queryByText(/Edited/)).toBeNull();
    await press('Send');
    expect(posts[0]?.body).toEqual({ action: 'accept', content: ONCE });
  });

  it.each(['Cancel', 'Escape'])('%s goes back to the values before the pencil', async (way) => {
    await show([mail('m1')]);
    await correct();
    await press('Edit');
    write('subject', 'Offerta 3');
    const outside = vi.fn((event: KeyboardEvent) => event.defaultPrevented);
    document.addEventListener('keydown', outside);
    if (way === 'Cancel') await press('Cancel');
    else {
      fireEvent.keyDown(field('subject'), { key: 'Escape', isComposing: true });
      // Safari ends the composition before this key, and says it only here.
      fireEvent.keyDown(field('subject'), { key: 'Escape', keyCode: 229 });
      expect(field('subject').value).toBe('Offerta 3');
      outside.mockClear();
      fireEvent.keyDown(field('subject'), { key: 'Escape' });
      await pass(0);
      expect(outside).not.toHaveBeenCalled();
    }
    document.removeEventListener('keydown', outside);
    expect(within(values()).getByText('Offerta 2')).toBeTruthy();
    expect(posts).toEqual([]);
    expect(document.activeElement).toBe(button('Edit'));
  });

  it('answers nothing while the fields are open, nor in the pause after them', async () => {
    await show([mail('m1')]);
    await press('Edit');
    const answers = ['Send', "Don't send", 'Other durations', 'Cancel run'];
    expect(answers.map((name) => button(name).disabled)).toEqual([true, true, true, true]);
    for (const way of ['Save', 'Cancel']) {
      await press(way, 0);
      expect(answers.map((name) => button(name).disabled)).toEqual([true, true, true, true]);
      await pass(599);
      expect(button('Send').disabled).toBe(true);
      await pass(1);
      expect(answers.map((name) => button(name).disabled)).toEqual([false, false, false, false]);
      await press('Edit');
    }
  });

  it('a double click on any button does it once', async () => {
    await show([mail('m1')]);
    const twice = async (name: string) => {
      act(() => {
        const target = button(name);
        target.click();
        target.click();
      });
      await pass(600);
    };
    await twice('Edit');
    expect(reads).toEqual(['m1']);
    write('subject', 'Offerta 2');
    await twice('Save');
    await twice('Edit');
    await twice('Cancel');
    expect(within(values()).getByText('Offerta 2')).toBeTruthy();
    await twice('Send');
    expect(posts).toHaveLength(1);
  });

  it('an empty field keeps the fields open and says so', async () => {
    await show([mail('m1')]);
    await press('Edit');
    write('subject', 'Offerta 2');
    write('body', ' \u200b\n');
    expect(screen.queryByRole('alert')).toBeNull();
    await press('Save');
    expect(screen.getByRole('alert').textContent).toBe('This field cannot be empty.');
    expect(field('body').getAttribute('aria-invalid')).toBe('true');
    expect(field('subject').getAttribute('aria-invalid')).toBeNull();
    expect(document.activeElement).toBe(field('body'));
    write('body', 'Ciao');
    expect(screen.queryByRole('alert')).toBeNull();
    await press('Save', 600);
    await press('Send');
    expect(posts[0]?.body.edits).toEqual({ subject: 'Offerta 2', body: 'Ciao' });
  });

  it('the focus goes to the first field, and back to the pencil', async () => {
    await show([mail('m1')]);
    button('Edit').focus();
    await press('Edit');
    expect(document.activeElement).toBe(field('subject'));
    await press('Save');
    expect(document.activeElement).toBe(button('Edit'));
    // Enter still held from Save presses nothing.
    expect(fireEvent.keyDown(button('Edit'), { key: 'Enter', repeat: true })).toBe(false);
  });

  it('a slow read leaves the card as it is, and takes no focus from a person gone elsewhere', async () => {
    server.readDelay = 5000;
    const view = await show([mail('m1'), mail('m2')]);
    await press('Edit');
    expect(button('Edit').getAttribute('aria-busy')).toBe('true');
    expect(within(values()).getByText('Offerta')).toBeTruthy();
    expect(button('Send').disabled).toBe(false);
    const toggle = toggleOf(1);
    toggle.focus();
    await pass(5000);
    expect(field('subject')).toBeTruthy();
    expect(document.activeElement).toBe(toggle);
    view.unmount();
  });

  it.each(['Send', 'Cancel run'])(
    'a read still on its way opens nothing after %s',
    async (name) => {
      Object.assign(server, { readDelay: 1000, resolve: BUSY });
      await show([mail('m1')]);
      await press('Edit');
      await press(name, 2000);
      expect(screen.getByText('Conversation busy: try again in a moment.')).toBeTruthy();
      expect(screen.queryByLabelText('Subject')).toBeNull();
      expect(button('Send').disabled).toBe(false);
      expect(button('Edit').getAttribute('aria-busy')).toBe('false');
    },
  );

  it.each([
    ['fails', { status: 500, body: 'down' }],
    ['finds it answered', GONE],
  ])('a read that %s says so and changes nothing', async (_, read) => {
    server.read = read;
    await show([mail('m1')]);
    await press('Edit');
    expect(screen.getByText('The full text could not be read. Try again.')).toBeTruthy();
    expect(button('Edit').disabled).toBe(false);
    expect(within(values()).getByText('Offerta')).toBeTruthy();
    server.read = undefined;
    await press('Edit');
    expect(field('subject')).toBeTruthy();
    expect(screen.queryByText('The full text could not be read. Try again.')).toBeNull();
  });

  it('a long text is corrected whole, and is left whole by a change to another', async () => {
    server.body = LONG;
    const cut = mail('m1', 'Offerta', `${LONG.slice(0, 16000).replaceAll('\n', '\n  ')}…`);
    const params = cut.presentation?.params ?? {};
    const row: Approval = {
      ...cut,
      presentation: {
        key: 'approval.gateway.mutation',
        params: { ...params, omitted: String(LONG.length - 16000) },
      },
    };
    await show([row]);
    const note = () => screen.queryByText(/more characters not shown/);
    expect(note()).toBeTruthy();
    await press('Edit');
    expect(field('body').value).toBe(LONG);
    write('subject', 'Offerta 2');
    await press('Save', 600);
    expect(note()).toBeTruthy();
    await press('Edit');
    write('body', `${LONG}!`);
    await press('Save', 600);
    expect(note()).toBeNull();
    expect(values().textContent).toContain('fine!');
    await press('Edit');
    write('body', LONG);
    await press('Save', 600);
    await press('Send');
    expect(posts[0]?.body.edits).toEqual({ subject: 'Offerta 2' });
  });

  it.each([
    ['busy', BUSY, 'Conversation busy: try again in a moment.'],
    ['a refused empty text', refused('empty', 'body'), 'Text: This field cannot be empty.'],
    [
      'a refused long text',
      refused('too_long', 'body'),
      'Text: The text is too long. Shorten it and try again.',
    ],
    [
      'any other refusal',
      refused('not_editable', 'subject'),
      'Subject: Your changes were not accepted and nothing was sent. Correct the text and try again.',
    ],
    [
      'a refusal of no field',
      { status: 400, body: '{"error":"the edit was refused","reason":"not_text"}' },
      'Your changes were not accepted and nothing was sent. Correct the text and try again.',
    ],
    [
      'a text too long to read',
      { status: 413, body: '{"error":"invalid mutation request body"}' },
      'The text is too long. Shorten it and try again.',
    ],
    [
      'answered elsewhere',
      GONE,
      "Couldn't resume this run. It may have already been answered or cancelled.",
    ],
  ])('an accept that fails keeps the correction and says why: %s', async (_, answer, words) => {
    server.resolve = answer;
    await show([mail('m1')]);
    await correct();
    await press('Send');
    expect(screen.getByText(words)).toBeTruthy();
    expect(within(values()).getByText('Offerta 2')).toBeTruthy();
    expect(within(values()).getByText(/Edited/)).toBeTruthy();

    server.resolve = CONTINUE;
    await press('Edit');
    expect(screen.queryByText(words)).toBeNull();
    write('subject', 'Offerta 3');
    await press('Save', 600);
    await press('Send');
    expect(posts.map(({ body }) => body.edits)).toEqual([
      { subject: 'Offerta 2' },
      { subject: 'Offerta 3' },
    ]);
    // A refusal is stored under its key: another text needs one of its own.
    expect(posts[0]?.key).toBeTruthy();
    expect(posts[1]?.key).not.toBe(posts[0]?.key);
  });
});

describe('a message corrected in a shared card', () => {
  it('its line shows the corrected subject, closed and once sent', async () => {
    server.resolve = PENDING;
    const { list } = await show([mail('m1'), mail('m2', 'Ordine')]);
    await correct();
    fireEvent.click(toggleOf(1));
    await pass(600);
    expect(lineAt(0).textContent).toContain('Offerta 2');
    fireEvent.click(toggleOf(0));
    await pass(600);
    await press('Send');
    expect(lineAt(0).textContent).toContain('Offerta 2');
    expect(lineAt(0).textContent).toContain(i18n.t('approval.message.held'));
    keepEdits(new Set(['m2']));
    await list(mail('m2', 'Ordine'));
    expect(lineAt(0).textContent).toContain('Offerta 2');
    fireEvent.click(toggleOf(0));
    await pass(0);
    expect(within(lineAt(0)).getByText(/Edited/)).toBeTruthy();
  });

  it('shows what is being sent when a poll drops the row before the reply', async () => {
    Object.assign(server, { resolve: PENDING, delay: 3000 });
    const { list } = await show([mail('m1'), mail('m2', 'Ordine')]);
    await correct();
    await press('Send');
    keepEdits(new Set(['m2']));
    await list(mail('m2', 'Ordine'));
    expect(within(values()).getByText('Offerta 2')).toBeTruthy();
    await pass(3000);
    expect(lineAt(0).textContent).toContain('Offerta 2');
  });

  it('no other line opens by itself while the fields are open', async () => {
    Object.assign(server, { resolve: PENDING, delay: 3000 });
    await show([mail('m1'), mail('m2', 'Ordine'), mail('m3', 'Terzo')]);
    await press('Send');
    fireEvent.click(toggleOf(1));
    await pass(600);
    await press('Edit');
    write('subject', 'Scritto');
    field('subject').focus();
    await pass(3000);
    expect(lineAt(0).textContent).toContain(i18n.t('approval.message.held'));
    expect(within(lineAt(1)).getByLabelText<HTMLInputElement>('Subject').value).toBe('Scritto');
    expect(document.activeElement).toBe(field('subject'));
    expect(toggleOf(2).getAttribute('aria-expanded')).toBe('false');
  });

  it('polls, a card drawn again and another line in between keep what was typed', async () => {
    const { list, unmount } = await show([mail('m1'), mail('m2', 'Ordine')]);
    await press('Edit');
    write('subject', 'Scritto');
    const typed = field('subject');
    await list(mail('m1'), mail('m2', 'Ordine'));
    expect(field('subject')).toBe(typed);
    fireEvent.click(toggleOf(1));
    await pass(600);
    expect(screen.queryByLabelText('Subject')).toBeNull();
    fireEvent.click(toggleOf(0));
    await pass(600);
    expect(field('subject').value).toBe('Scritto');
    unmount();
    await show([mail('m1'), mail('m2', 'Ordine')]);
    expect(field('subject').value).toBe('Scritto');
    // The person did not press here: the focus is where it was.
    expect(document.activeElement).toBe(document.body);
  });

  it('answered by somebody else while it is written, its line says so and sends nothing', async () => {
    const { list } = await show([mail('m1'), mail('m2', 'Ordine')]);
    await press('Edit');
    write('subject', 'Scritto');
    keepEdits(new Set(['m2']));
    await list(mail('m2', 'Ordine'));
    expect(lineAt(0).textContent).toContain('No longer waiting');
    expect(screen.queryByLabelText('Subject')).toBeNull();
    expect(within(lineAt(0)).queryByText('Scritto')).toBeNull();
    expect(posts).toEqual([]);
  });
});
