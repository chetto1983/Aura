import {
  AssistantRuntimeProvider,
  useExternalStoreRuntime,
  type AssistantRuntime,
  type AttachmentAdapter,
  type DictationAdapter,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { useEffect } from 'react';
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { switchableMatchMedia } from '../../test/mediaQuery';
import { PHONE_QUERY } from '../../shell/breakpoints';
import { Composer } from '../Composer';
import type { ComposerSkillRow } from '../composer/api';
import type { ComposerStop } from '../composer/ComposerActions';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';

// The composer's one row on a phone, over the real assistant-ui runtime: the file picker, the
// draft and the dictation session are the library's, and a double of them would hide how they
// react to what mounts and unmounts.

const voice = vi.hoisted(() => ({ stt: true }));

vi.mock('../voice/voiceModeContext', () => ({
  useVoiceMode: () => ({
    caps: { tts: false, stt: voice.stt },
    voiceMode: false,
    turnWasDictated: false,
    toggleVoiceMode: vi.fn(),
    markTurnDictated: vi.fn(),
    clearTurnDictated: vi.fn(),
  }),
}));

const SKILLS: readonly ComposerSkillRow[] = [
  { name: 'pdf', description: 'Read and write PDF files', type: 'instruction' },
  { name: 'docx', description: 'Word documents', type: 'instruction' },
];

const attachments: AttachmentAdapter = {
  accept: '*',
  add: ({ file }) =>
    Promise.resolve({
      id: file.name,
      type: 'file',
      name: file.name,
      contentType: file.type,
      file,
      status: { type: 'requires-action', reason: 'composer-send' },
    }),
  remove: () => Promise.resolve(),
  send: (attachment) =>
    Promise.resolve({ ...attachment, status: { type: 'complete' }, content: [] }),
};

const dictation: DictationAdapter = {
  listen() {
    const session: DictationAdapter.Session = {
      status: { type: 'running' },
      stop: () => Promise.resolve(),
      cancel: () => undefined,
      onSpeechStart: () => () => undefined,
      onSpeechEnd: () => () => undefined,
      onSpeech: () => () => undefined,
    };
    return session;
  },
};

interface HarnessProps {
  readonly running?: boolean;
  readonly locked?: boolean;
  readonly steer?: (text: string) => void;
  readonly stop?: ComposerStop;
  readonly effort?: string;
  readonly onEffort?: (effort: string) => void;
  /** What the shell says lies under the composer's sheet. */
  readonly coverKey?: string;
}

const held: { runtime?: AssistantRuntime } = {};
const sent: string[] = [];
const cancelled = vi.fn();

function Harness({
  running = false,
  locked = false,
  steer,
  stop,
  effort,
  onEffort,
  coverKey = 'c1',
}: HarnessProps) {
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages: [],
    isRunning: running,
    convertMessage: (message) => message,
    onNew: (message) => {
      sent.push(message.content.map((part) => (part.type === 'text' ? part.text : '')).join(''));
      return Promise.resolve();
    },
    onCancel: () => {
      cancelled();
      return Promise.resolve();
    },
    adapters: { attachments, dictation },
  });
  useEffect(() => {
    held.runtime = runtime;
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <SidePanelContext.Provider value={{ coverKey } as SidePanelSlot}>
        <Composer
          approvalLocked={locked}
          steerAvailable
          stop={stop}
          {...(steer === undefined ? {} : { onSteerSubmit: steer })}
          skills={SKILLS}
          effort={effort ?? 'auto'}
          effortLevels={['auto', 'off', 'high']}
          onEffortChange={onEffort ?? (() => undefined)}
        />
      </SidePanelContext.Provider>
    </AssistantRuntimeProvider>
  );
}

const field = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Ask Aura' });
const type = (text: string) => {
  fireEvent.change(field(), { target: { value: text } });
};
const more = () => screen.getByRole('button', { name: 'Add or adjust' });
const sheet = () => screen.getByRole('dialog', { name: 'Add or adjust' });
const openSheet = () => {
  more().focus();
  fireEvent.click(more());
  return sheet();
};

/** The row's buttons, in the order they are read and tabbed. */
function rowButtons() {
  const zone = screen.getByTestId('chat-composer');
  return [...zone.querySelectorAll('button:not([hidden])')].map((button) =>
    button.getAttribute('aria-label'),
  );
}

const attach = (name: string) =>
  act(async () => {
    await held.runtime?.thread.composer.addAttachment(
      new File(['x'], name, { type: 'text/plain' }),
    );
  });

let media: ReturnType<typeof switchableMatchMedia>;

beforeEach(() => {
  voice.stt = true;
  sent.length = 0;
  cancelled.mockClear();
  Element.prototype.scrollIntoView = vi.fn();
  media = switchableMatchMedia(true, PHONE_QUERY);
  vi.stubGlobal('matchMedia', media.matchMedia);
});

afterEach(() => {
  vi.unstubAllGlobals();
  for (const input of document.querySelectorAll('body > input[type="file"]')) input.remove();
});

describe('Composer on a phone: the row', () => {
  it('holds "+", the field and the microphone while idle and empty', () => {
    render(<Harness />);

    expect(rowButtons()).toEqual(['Add or adjust', 'Dictate']);
    expect(more().compareDocumentPosition(field())).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(screen.queryByRole('combobox')).toBeNull();
  });

  it('adds Send for text, and for an attachment', async () => {
    render(<Harness />);

    type('Hello');
    expect(rowButtons()).toEqual(['Add or adjust', 'Dictate', 'Send message']);

    type('');
    expect(rowButtons()).toEqual(['Add or adjust', 'Dictate']);

    await attach('notes.txt');
    expect(rowButtons()).toContain('Send message');
  });

  it('has no microphone where there is no dictation, and Send from the first letter', () => {
    voice.stt = false;
    render(<Harness />);
    expect(rowButtons()).toEqual(['Add or adjust']);

    type('H');
    expect(rowButtons()).toEqual(['Add or adjust', 'Send message']);
  });

  it('shows Stop while Aura works, the steer button with text, and Send when she ends', () => {
    const steer = vi.fn();
    const { rerender } = render(<Harness running steer={steer} />);
    expect(rowButtons()).toEqual(['Add or adjust', 'Stop the current response']);

    type('Also the totals');
    expect(rowButtons()).toEqual([
      'Add or adjust',
      'Redirect the current turn',
      'Stop the current response',
    ]);

    fireEvent.click(screen.getByRole('button', { name: 'Stop the current response' }));
    expect(cancelled).toHaveBeenCalledOnce();
    expect(field().value).toBe('Also the totals');

    rerender(<Harness steer={steer} />);
    expect(rowButtons()).toEqual(['Add or adjust', 'Dictate', 'Send message']);
    expect(field().value).toBe('Also the totals');
    expect(steer).not.toHaveBeenCalled();
  });

  it('keeps the way to end a dictation when a run starts under it', () => {
    const { rerender } = render(<Harness />);
    type('Half');
    fireEvent.click(screen.getByRole('button', { name: 'Dictate' }));

    rerender(<Harness running />);

    // Two buttons at most: the correction waits for the dictation to end.
    expect(rowButtons()).toEqual(['Add or adjust', 'Stop dictation', 'Stop the current response']);
  });

  it('locks every button while a card waits, Stop included', () => {
    render(<Harness running locked />);

    expect(more()).toHaveProperty('disabled', false);
    expect(more().closest('fieldset')).toHaveProperty('disabled', true);
    expect(screen.getByRole('button', { name: 'Stop the current response' })).toHaveProperty(
      'disabled',
      true,
    );
  });
});

// An answer on its way still counts as a card that waits, so the lock is on when Stop matters most.
describe('Composer with a Stop of its own', () => {
  it.each([
    ['on a phone', true],
    ['from 48rem up', false],
  ])('%s: only Stop works under the lock, once', (_name, phone) => {
    media.set(phone);
    const onPress = vi.fn();
    const { rerender } = render(<Harness locked stop={{ busy: false, onPress }} />);
    const stop = () => screen.getByRole('button', { name: 'Stop the current response' });
    const buttons = [...screen.getByTestId('chat-composer').querySelectorAll('button')];
    const usable = buttons.filter((button) => !button.hidden && !button.matches(':disabled'));
    expect(usable).toEqual([stop()]);
    expect(field().matches(':disabled')).toBe(true);

    fireEvent.click(stop());
    expect(onPress).toHaveBeenCalledOnce();
    expect(cancelled).not.toHaveBeenCalled();

    rerender(<Harness locked stop={{ busy: true, onPress }} />);
    fireEvent.click(stop());
    expect(onPress).toHaveBeenCalledOnce();
  });
});

describe('Composer on a phone: a run that ends under the finger', () => {
  // The clock is the only thing that says how long the new buttons have been there.
  const endARun = () => {
    const clock = vi.spyOn(performance, 'now').mockReturnValue(1000);
    const view = render(<Harness running />);
    type('Also');
    view.rerender(<Harness />);
    return clock;
  };
  const tap = (name: string) => {
    fireEvent.click(screen.getByRole('button', { name }), { detail: 1 });
  };

  it('takes no tap meant for Stop or the correction', async () => {
    const clock = endARun();
    clock.mockReturnValue(1300);

    tap('Send message');
    tap('Dictate');

    await act(() => Promise.resolve());
    expect(sent).toEqual([]);
    expect(field().value).toBe('Also');
    expect(screen.queryByRole('button', { name: 'Stop dictation' })).toBeNull();
    clock.mockRestore();
  });

  it('takes a tap once the buttons have been there a moment', async () => {
    const clock = endARun();
    clock.mockReturnValue(1400);

    tap('Send message');

    await waitFor(() => {
      expect(sent).toEqual(['Also']);
    });
    clock.mockRestore();
  });

  it('takes a key or a screen reader at once', async () => {
    const clock = endARun();

    fireEvent.click(screen.getByRole('button', { name: 'Send message' }), { detail: 0 });

    await waitFor(() => {
      expect(sent).toEqual(['Also']);
    });
    clock.mockRestore();
  });

  it('takes it at once from 48rem up', async () => {
    media.set(false);
    const clock = endARun();

    tap('Send message');

    await waitFor(() => {
      expect(sent).toEqual(['Also']);
    });
    clock.mockRestore();
  });
});

describe('Composer on a phone: the "+" sheet', () => {
  it('lists attachments, the effort with its level and the skills', () => {
    render(<Harness effort="high" />);
    const dialog = openSheet();

    expect(within(dialog).getByRole('button', { name: 'Add files' })).toBeDefined();
    const effort = within(dialog).getByRole('group', { name: 'Reasoning effort High' });
    expect(effort.textContent).toContain('High');
    expect(within(effort).getByRole('button', { name: 'High' }).getAttribute('aria-pressed')).toBe(
      'true',
    );
    expect(within(dialog).getByRole('button', { name: /pdf/ })).toBeDefined();
    expect(within(dialog).getByRole('button', { name: /docx/ })).toBeDefined();
  });

  it('changes the effort without a second layer over the sheet', () => {
    const onEffort = vi.fn();
    render(<Harness onEffort={onEffort} />);

    fireEvent.click(within(openSheet()).getByRole('button', { name: 'Off' }));

    expect(onEffort).toHaveBeenCalledWith('off');
    expect(screen.getAllByRole('dialog')).toHaveLength(1);
  });

  it('closes, then opens the picker, and takes the file it answers with', async () => {
    render(<Harness />);

    fireEvent.click(within(openSheet()).getByRole('button', { name: 'Add files' }));

    expect(screen.queryByRole('dialog')).toBeNull();
    const picker = document.querySelector<HTMLInputElement>('body > input[type="file"]');
    if (picker === null) throw new Error('no file picker was opened');
    const file = new File(['x'], 'photo.jpg', { type: 'image/jpeg' });
    Object.defineProperty(picker, 'files', { value: [file] });
    await act(async () => {
      fireEvent.change(picker);
      await Promise.resolve();
    });

    await waitFor(() => {
      expect(held.runtime?.thread.composer.getState().attachments).toHaveLength(1);
    });
  });

  it('takes the file of a picker the window widened under', async () => {
    render(<Harness />);
    fireEvent.click(within(openSheet()).getByRole('button', { name: 'Add files' }));
    const picker = document.querySelector<HTMLInputElement>('body > input[type="file"]');
    if (picker === null) throw new Error('no file picker was opened');

    act(() => {
      media.set(false);
    });
    Object.defineProperty(picker, 'files', { value: [new File(['x'], 'turned.jpg')] });
    await act(async () => {
      fireEvent.change(picker);
      await Promise.resolve();
    });

    expect(await screen.findByText('turned.jpg')).toBeDefined();
  });

  it('closes when the shell puts something else there, and stays closed', () => {
    const { rerender } = render(<Harness />);
    openSheet();

    rerender(<Harness coverKey="c2" />);
    expect(screen.queryByRole('dialog')).toBeNull();

    rerender(<Harness />);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it.each([
    ['', '/pdf '],
    ['the tables', '/pdf the tables'],
    ['/docx the tables', '/pdf the tables'],
    ['/nope the tables', '/pdf /nope the tables'],
  ])('writes the skill ahead of "%s" and returns to the field', (draft, expected) => {
    render(<Harness />);
    type(draft);

    fireEvent.click(within(openSheet()).getByRole('button', { name: /pdf/ }));

    expect(screen.queryByRole('dialog')).toBeNull();
    expect(field().value).toBe(expected);
    expect(document.activeElement).toBe(field());
    expect(field().selectionStart).toBe(expected.length);
  });

  it('closes when a card arrives, and does not come back once it is answered', () => {
    const { rerender } = render(<Harness />);
    openSheet();

    rerender(<Harness locked />);
    expect(screen.queryByRole('dialog')).toBeNull();

    rerender(<Harness />);
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});

describe('Composer across 48rem', () => {
  it('takes the file of a picker the window narrowed under', async () => {
    media.set(false);
    render(<Harness />);
    fireEvent.click(screen.getByRole('button', { name: 'Add files' }));
    const pickers = document.querySelectorAll<HTMLInputElement>('body > input[type="file"]');
    expect(pickers).toHaveLength(1);
    const [picker] = pickers;
    if (picker === undefined) throw new Error('no file picker was opened');

    act(() => {
      media.set(true);
    });
    Object.defineProperty(picker, 'files', { value: [new File(['x'], 'upright.jpg')] });
    await act(async () => {
      fireEvent.change(picker);
      await Promise.resolve();
    });

    expect(await screen.findByText('upright.jpg')).toBeDefined();
  });

  it('adds no hidden button on a window that was never a phone', () => {
    media.set(false);
    const { container } = render(<Harness />);

    expect(container.querySelector('button[hidden]')).toBeNull();
  });

  it('keeps the field itself, with its draft, its attachments and the focus', async () => {
    render(<Harness />);
    const input = field();
    input.focus();
    type('Draft to keep');
    await attach('one.txt');
    await attach('two.txt');

    act(() => {
      media.set(false);
    });
    expect(field()).toBe(input);
    expect(screen.queryByRole('button', { name: 'Add or adjust' })).toBeNull();
    expect(screen.getByRole('combobox')).toBeDefined();

    act(() => {
      media.set(true);
    });
    expect(field()).toBe(input);
    expect(input.value).toBe('Draft to keep');
    expect(document.activeElement).toBe(input);
    expect(screen.getByText('one.txt')).toBeDefined();
    expect(screen.getByText('two.txt')).toBeDefined();
  });

  it('does not bring the sheet back after a wide window', () => {
    render(<Harness />);
    openSheet();

    act(() => {
      media.set(false);
    });
    expect(screen.queryByRole('dialog')).toBeNull();
    act(() => {
      media.set(true);
    });
    expect(screen.queryByRole('dialog')).toBeNull();
  });
});
