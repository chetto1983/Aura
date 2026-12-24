import { StrictMode } from 'react';
import {
  AssistantRuntimeProvider,
  useExternalStoreRuntime,
  type ThreadMessageLike,
} from '@assistant-ui/react';
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { Composer, type ComposerDraftPrompt } from '../Composer';
import {
  ComposerDraftKeyContext,
  composerKey,
  forgetUnsent,
  moveUnsent,
  readUnsent,
} from '../unsentText';

// Operator, 2026-12-24: a text typed and not sent was lost when a mail notification loaded Aura
// again. The real composer runtime and the real storage run here.

vi.mock('../voice/voiceModeContext', () => ({
  useVoiceMode: () => ({ caps: { tts: false, stt: false }, markTurnDictated: vi.fn() }),
}));

const NEW = composerKey('', 'ada');

interface HarnessProps {
  readonly draftKey: string | null;
  readonly running?: boolean;
  readonly prompt?: ComposerDraftPrompt;
}

function Harness({ draftKey, running = false, prompt }: HarnessProps) {
  const runtime = useExternalStoreRuntime<ThreadMessageLike>({
    messages: [],
    isRunning: running,
    convertMessage: (message) => message,
    onNew: () => Promise.resolve(),
  });
  return (
    <AssistantRuntimeProvider runtime={runtime}>
      <ComposerDraftKeyContext.Provider value={draftKey}>
        <Composer draftPrompt={prompt} />
      </ComposerDraftKeyContext.Provider>
    </AssistantRuntimeProvider>
  );
}

const show = (props: HarnessProps) =>
  render(
    <StrictMode>
      <Harness {...props} />
    </StrictMode>,
  );
const again = (view: ReturnType<typeof show>, props: HarnessProps) => {
  view.rerender(
    <StrictMode>
      <Harness {...props} />
    </StrictMode>,
  );
};
const field = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Ask Aura' });
const type = (text: string) => {
  fireEvent.change(field(), { target: { value: text } });
};

beforeEach(() => {
  localStorage.clear();
});

describe('the composer keeps what was not sent', () => {
  it.each([
    ['a conversation', 'c-1'],
    ['a new chat', NEW],
  ])('of %s, across a page that unmounts it', (_, draftKey) => {
    const first = show({ draftKey });
    type('two lines\nand not sent');
    first.unmount();

    show({ draftKey });
    expect(field().value).toBe('two lines\nand not sent');
  });

  it('with its own conversation, and not in the next one', () => {
    const view = show({ draftKey: 'c-1' });
    type('for the first');
    again(view, { draftKey: 'c-2' });
    expect(field().value).toBe('');
    type('for the second');
    again(view, { draftKey: 'c-1' });
    expect(field().value).toBe('for the first');
    again(view, { draftKey: 'c-2' });
    expect(field().value).toBe('for the second');
  });

  it('until it is sent, or deleted by hand', async () => {
    const view = show({ draftKey: 'c-1' });
    type('sent');
    fireEvent.click(screen.getByRole('button', { name: 'Send message' }));
    await waitFor(() => {
      expect(field().value).toBe('');
    });
    expect(readUnsent('c-1')).toBe('');
    type('typed');
    type('');
    view.unmount();
    show({ draftKey: 'c-1' });
    expect(field().value).toBe('');
  });

  it('typed while the new chat gets its conversation, which then owns it', () => {
    const view = show({ draftKey: NEW, running: true });
    type('and one more thing');
    moveUnsent(NEW, 'c-9');
    again(view, { draftKey: 'c-9', running: true });
    expect(field().value).toBe('and one more thing');
    expect(readUnsent('c-9')).toBe('and one more thing');
    expect(readUnsent(NEW)).toBe('');
  });

  it('and does not carry it when a conversation with its own text is opened from a new chat', () => {
    const view = show({ draftKey: 'c-1' });
    type('kept');
    again(view, { draftKey: NEW, running: true });
    type('new');
    again(view, { draftKey: 'c-1', running: true });
    expect(field().value).toBe('kept');
    expect(readUnsent(NEW)).toBe('new');
  });

  it('behind a text prepared for the conversation it arrives in', () => {
    const view = show({ draftKey: 'c-2' });
    type('already here');
    again(view, { draftKey: 'c-1' });
    again(view, { draftKey: 'c-2', prompt: { text: 'Remind Anna', nonce: 1, keepTyped: true } });
    expect(field().value).toBe('Remind Anna\n\nalready here');
    expect(readUnsent('c-2')).toBe('Remind Anna\n\nalready here');
  });

  it('nowhere outside the shell', () => {
    show({ draftKey: null });
    type('somewhere else');
    expect(localStorage).toHaveLength(0);
  });

  it('only for the identity that typed it, until the sign-out', () => {
    const view = show({ draftKey: NEW });
    type('mine');
    again(view, { draftKey: composerKey('', 'bruno') });
    expect(field().value).toBe('');
    localStorage.setItem('aura.other', 'stays');
    act(forgetUnsent);
    expect(readUnsent(NEW)).toBe('');
    expect(localStorage.getItem('aura.other')).toBe('stays');
  });

  it('goes on without a storage that refuses', () => {
    const refuse = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('full', 'QuotaExceededError');
    });
    show({ draftKey: 'c-1' });
    type('still typed');
    expect(field().value).toBe('still typed');
    refuse.mockRestore();
  });
});
