import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../../i18n/i18n';
import type { ComposerSkillRow } from '../../composer/api';
import {
  answering,
  MAIN,
  open,
  reset,
  server,
  settle,
  talk,
} from '../../__tests__/mainChatHarness';
import { layOut, putLayoutBack } from '../../__tests__/threadLayout';

// What a '/' command does to the box it is given from: nothing the person wrote or attached is lost.

const SKILLS: readonly ComposerSkillRow[] = [
  { name: 'pdf', description: 'Read a PDF', type: 'instruction' },
  { name: 'verbale', description: 'Write the minutes', type: 'instruction' },
];
vi.mock('../../composer/useComposerSkills', () => ({ useComposerSkills: () => SKILLS }));

vi.mock('../../attachments/auraAttachmentAdapter', () => ({
  createAuraAttachmentAdapter: () => ({
    accept: '*',
    // eslint-disable-next-line @typescript-eslint/require-await
    async *add({ file }: { file: File }) {
      yield {
        id: 'asset-1',
        type: 'document',
        name: file.name,
        contentType: file.type,
        file,
        status: { type: 'requires-action', reason: 'composer-send' },
      };
    },
    send: (attachment: object) =>
      Promise.resolve({ ...attachment, status: { type: 'complete' }, content: [] }),
    remove: () => Promise.resolve(),
    assetFor: () => undefined,
  }),
}));

const CLEAR = `/api/conversations/${MAIN}/clear`;
const COMPACT = `/api/conversations/${MAIN}/compact`;
const posted = () => server.sent.map(({ url }) => url).filter((url) => !url.endsWith('/seen'));
const box = () => screen.getByRole<HTMLTextAreaElement>('textbox');
const enter = () => fireEvent.keyDown(box(), { key: 'Enter', code: 'Enter' });

/** Types `text`, the caret where the `|` stands. */
function type(text: string) {
  const at = text.indexOf('|');
  const field = box();
  fireEvent.change(field, { target: { value: text.replace('|', '') } });
  field.setSelectionRange(at, at);
  fireEvent.select(field);
}
/** The box as it is, a `|` where the caret stands. */
function typed() {
  const { value, selectionStart, selectionEnd } = box();
  expect(selectionEnd).toBe(selectionStart);
  return `${value.slice(0, selectionStart)}|${value.slice(selectionStart)}`;
}

/** An answer that arrives a piece at a time. */
function streaming() {
  const encoder = new TextEncoder();
  let to: ReadableStreamDefaultController<Uint8Array> | undefined;
  const frame = (value: object) =>
    to?.enqueue(encoder.encode(`data: ${JSON.stringify(value)}\n\n`));
  const answer = () =>
    Promise.resolve(
      new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            to = controller;
            frame({ type: 'RUN_STARTED', threadId: MAIN, runId: 'run-1' });
            frame({ type: 'TEXT_MESSAGE_START', messageId: 'live' });
          },
        }),
        { status: 200, headers: { 'Content-Type': 'text/event-stream' } },
      ),
    );
  const piece = async (delta: string) => {
    frame({ type: 'TEXT_MESSAGE_CONTENT', messageId: 'live', delta });
    await settle();
  };
  return { answer, piece };
}

async function whileAuraAnswers() {
  const run = streaming();
  server.runs = [run.answer];
  const page = open();
  await screen.findByText('turn 4');
  page.send('turn 5');
  await run.piece('one');
  return run;
}

async function atRest() {
  const page = open();
  await screen.findByText('turn 4');
  return page;
}

beforeEach(() => {
  reset();
  server.turns = talk(4);
  layOut();
});

afterEach(async () => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  putLayoutBack();
  localStorage.clear();
  await i18n.changeLanguage('en');
});

describe('the highlighted row while Aura answers', () => {
  it('is still the command the person went to', async () => {
    server.clearStatus = 409;
    const run = await whileAuraAnswers();
    type('/|');
    fireEvent.keyDown(box(), { key: 'ArrowDown' });
    await run.piece(' two');
    enter();
    await screen.findByRole('alert');
    expect(posted()).toEqual(['/agent/run', CLEAR]);
  });

  it('is still the skill the person went to', async () => {
    const run = await whileAuraAnswers();
    type('/|');
    for (let i = 0; i < 3; i++) fireEvent.keyDown(box(), { key: 'ArrowDown' });
    await run.piece(' two');
    enter();
    expect(box().value).toBe('/verbale ');
  });
});

describe('a command chosen in the menu', () => {
  it.each([
    ['scrivi a Mario che arrivo alle nove /cle|', 'scrivi a Mario che arrivo alle nove |'],
    ['/cle| scrivi a Mario', '|scrivi a Mario'],
    ['scrivi a Mario /cle| alle nove', 'scrivi a Mario |alle nove'],
    ['scrivi a Mario\n/cle|\nalle nove', 'scrivi a Mario\n|\nalle nove'],
    ['cos’è /clear ? /cle|', 'cos’è /clear ? |'],
    ['/cle|', '|'],
  ])('takes only its word out of %j', async (before, after) => {
    await atRest();
    type(before);
    enter();
    await waitFor(() => {
      expect(posted()).toEqual([CLEAR]);
    });
    expect(typed()).toBe(after);
  });

  it('leaves the words also when it is refused, and when it is picked with the pointer', async () => {
    server.clearStatus = 423;
    await atRest();
    type('scrivi a Mario /cle| alle nove');
    fireEvent.click(screen.getByRole('option', { name: /Clear/ }));
    await screen.findByRole('alert');
    expect(typed()).toBe('scrivi a Mario |alle nove');
    expect(screen.queryByRole('listbox')).toBeNull();
  });

  it('is found by its name and by its label, in the page’s language', async () => {
    await i18n.changeLanguage('it');
    await atRest();
    type('/ricom|');
    enter();
    await waitFor(() => {
      expect(posted()).toEqual([CLEAR]);
    });
  });
});

describe('Enter with no row to choose', () => {
  it('sends the message: a word of a command’s description is no command', async () => {
    server.runs = [answering('turn 6', 5, 6)];
    await atRest();
    type('avvia con /start|');
    enter();
    await screen.findByText('turn 6');
    expect(posted()).toEqual(['/agent/run']);
    expect(server.sent.find(({ url }) => url === '/agent/run')?.body).toMatchObject({
      messages: [{ content: 'avvia con /start' }],
    });
  });

  it('gives the message to the answer that runs', async () => {
    await whileAuraAnswers();
    type('guarda in /srv/dati|');
    enter();
    await waitFor(() => {
      expect(server.sent.at(-1)).toEqual({
        url: '/agent/runs/run-1/steer',
        body: { text: 'guarda in /srv/dati' },
      });
    });
  });

  it('still waits for the list of the files after an @', async () => {
    await atRest();
    type('leggi @rel|');
    enter();
    expect(posted()).toEqual([]);
    expect(box().value).toBe('leggi @rel');
  });
});

describe('a command sent whole with a file in the box', () => {
  it.each([
    [
      'the Send button',
      () => fireEvent.click(screen.getByRole('button', { name: 'Send message' })),
    ],
    ['Enter, the menu closed', enter],
  ])('from %s keeps the file', async (_, send) => {
    await atRest();
    fireEvent.paste(box(), {
      clipboardData: { files: [new File(['x'], 'manual.pdf', { type: 'application/pdf' })] },
    });
    await screen.findByText('manual.pdf');
    type('/compact|');
    fireEvent.keyDown(box(), { key: 'Escape' });
    expect(screen.queryByRole('listbox')).toBeNull();
    send();
    await waitFor(() => {
      expect(posted()).toEqual([COMPACT]);
    });
    expect(box().value).toBe('');
    expect(screen.getByText('manual.pdf')).toBeTruthy();
  });
});
