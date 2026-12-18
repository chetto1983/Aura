import { fireEvent, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import '../../i18n/i18n';
import { useComposerDraft } from '../../shell/useComposerDraft';
import { Composer } from '../Composer';

const h = vi.hoisted(() => ({
  setText: vi.fn(),
  addAttachment: vi.fn(),
  // This test never touches the mic, but the shared ComposerPrimitive double renders it, so
  // the handle carries the two spies the double reads rather than the double guessing.
  startDictation: vi.fn(),
  stopDictation: vi.fn(),
  auiState: {
    thread: { isRunning: false, capabilities: { dictation: true } },
    composer: { text: '', dictation: undefined, isEditing: true, attachments: [] },
  },
}));

vi.mock('@assistant-ui/react', async () => ({
  ...(await import('./composerPrimitiveMock')).spread(h),
  useAui: () => ({
    // assistant-ui 0.15 exposes the scopes as PROPERTIES (aui.composer), not calls.
    composer: {
      setText: h.setText,
      startDictation: vi.fn(),
      stopDictation: vi.fn(),
      getState: () => h.auiState.composer,
    },
  }),
  useAuiState: <T,>(selector: (state: typeof h.auiState) => T): T => selector(h.auiState),
}));

vi.mock('../voice/voiceModeContext', () => ({
  useVoiceMode: () => ({
    caps: { tts: false, stt: false },
    voiceMode: false,
    turnWasDictated: false,
    toggleVoiceMode: vi.fn(),
    markTurnDictated: vi.fn(),
    clearTurnDictated: vi.fn(),
  }),
}));

beforeEach(() => {
  vi.resetAllMocks();
  h.auiState.thread = { isRunning: false, capabilities: { dictation: true } };
  h.auiState.composer = { text: '', dictation: undefined, isEditing: true, attachments: [] };
});

describe('Composer draft prompt ownership', () => {
  it('acknowledges an unlocked draft nonce exactly once after applying it', () => {
    const draftPrompt = { text: 'Answer from release-notes.pdf', nonce: 23 };
    const onDraftPromptConsumed = vi.fn();
    const { rerender } = render(
      <Composer draftPrompt={draftPrompt} onDraftPromptConsumed={onDraftPromptConsumed} />,
    );

    expect(h.setText).toHaveBeenCalledTimes(1);
    expect(h.setText).toHaveBeenCalledWith(draftPrompt.text);
    expect(onDraftPromptConsumed).toHaveBeenCalledTimes(1);
    expect(onDraftPromptConsumed).toHaveBeenCalledWith(draftPrompt.nonce);

    rerender(<Composer draftPrompt={draftPrompt} onDraftPromptConsumed={onDraftPromptConsumed} />);
    expect(h.setText).toHaveBeenCalledTimes(1);
    expect(onDraftPromptConsumed).toHaveBeenCalledTimes(1);
  });

  it('keeps what the operator typed after the packed pins', () => {
    h.auiState.composer.text = 'ciao';
    const { rerender } = render(
      <Composer draftPrompt={{ text: 'X', nonce: 1, keepTyped: true }} />,
    );
    expect(h.setText).toHaveBeenCalledExactlyOnceWith('X\n\nciao');

    // Without keepTyped the typed text is replaced, as before.
    rerender(<Composer draftPrompt={{ text: 'Y', nonce: 2 }} />);
    expect(h.setText).toHaveBeenLastCalledWith('Y');
  });

  it('puts the packed pins alone into an empty composer, and holds them while locked', () => {
    const draftPrompt = { text: 'X', nonce: 3, keepTyped: true };
    const { rerender } = render(<Composer approvalLocked draftPrompt={draftPrompt} />);
    expect(h.setText).not.toHaveBeenCalled();
    h.auiState.composer.text = 'typed while locked';
    rerender(<Composer draftPrompt={draftPrompt} />);
    expect(h.setText).toHaveBeenCalledExactlyOnceWith('X\n\ntyped while locked');
  });

  it('keeps both packs sent while locked, the newer first, as typed text is kept', () => {
    h.auiState.composer.text = 'typed';
    // The shell's draft state with the panel's "send to the agent" as one button per pack.
    function Shell({ locked }: { locked: boolean }) {
      const { draftPrompt, requestComposerDraft, consumeComposerDraft } = useComposerDraft(
        () => undefined,
      );
      return (
        <>
          {['pack 1', 'pack 2', 'pack 3'].map((text) => (
            <button
              key={text}
              type="button"
              onClick={() => {
                requestComposerDraft(text, true);
              }}
            >
              {text}
            </button>
          ))}
          <Composer
            approvalLocked={locked}
            draftPrompt={draftPrompt}
            onDraftPromptConsumed={consumeComposerDraft}
          />
        </>
      );
    }
    const pack = (name: string) => {
      fireEvent.click(screen.getByRole('button', { name }));
    };
    const { rerender } = render(<Shell locked />);
    pack('pack 1');
    pack('pack 2');
    expect(h.setText).not.toHaveBeenCalled();
    rerender(<Shell locked={false} />);
    expect(h.setText).toHaveBeenCalledExactlyOnceWith('pack 2\n\npack 1\n\ntyped');

    // Once applied, the next pack goes ahead of the composer text alone.
    pack('pack 3');
    expect(h.setText).toHaveBeenLastCalledWith('pack 3\n\ntyped');
  });

  it('keeps a pack sent while locked when a plain draft follows it, the pack first', () => {
    h.auiState.composer.text = 'typed';
    function Shell({ locked }: { locked: boolean }) {
      const { draftPrompt, requestComposerDraft, consumeComposerDraft } = useComposerDraft(
        () => undefined,
      );
      return (
        <>
          <button
            type="button"
            onClick={() => {
              requestComposerDraft('pack', true);
            }}
          >
            pack
          </button>
          <button
            type="button"
            onClick={() => {
              requestComposerDraft('ask about the PDF');
            }}
          >
            draft
          </button>
          <Composer
            approvalLocked={locked}
            draftPrompt={draftPrompt}
            onDraftPromptConsumed={consumeComposerDraft}
          />
        </>
      );
    }
    const { rerender } = render(<Shell locked />);
    fireEvent.click(screen.getByRole('button', { name: 'pack' }));
    fireEvent.click(screen.getByRole('button', { name: 'draft' }));
    rerender(<Shell locked={false} />);
    expect(h.setText).toHaveBeenCalledExactlyOnceWith('pack\n\nask about the PDF\n\ntyped');
  });

  it('puts the packed pins alone into an empty composer', () => {
    render(<Composer draftPrompt={{ text: 'X', nonce: 4, keepTyped: true }} />);
    expect(h.setText).toHaveBeenCalledExactlyOnceWith('X');
  });

  it('defers a locked draft and applies it exactly once after unlock', () => {
    const draftPrompt = { text: 'Answer from manual.pdf', nonce: 17 };
    const { rerender } = render(<Composer approvalLocked draftPrompt={draftPrompt} />);
    const input = screen.getByLabelText('Ask Aura');
    // The hidden file input belongs to ComposerPrimitive.AddAttachment now; the attach
    // button is the control Aura renders, and it is what must stay untouched here.
    const pickerClicks = vi.fn();
    const sendClicks = vi.fn();
    screen.getByLabelText('Add files').addEventListener('click', pickerClicks);
    screen.getByRole('button', { name: 'Send message' }).addEventListener('click', sendClicks);

    expect(h.setText).not.toHaveBeenCalled();
    expect(input).toHaveProperty('disabled', true);
    expect(document.activeElement).not.toBe(input);

    rerender(<Composer draftPrompt={draftPrompt} />);

    expect(h.setText).toHaveBeenCalledTimes(1);
    expect(h.setText).toHaveBeenCalledWith(draftPrompt.text);
    expect(document.activeElement).toBe(input);
    expect(input).toHaveProperty('disabled', false);
    fireEvent.change(input, { target: { value: 'editable follow-up' } });
    expect(input).toHaveProperty('value', 'editable follow-up');

    rerender(<Composer draftPrompt={draftPrompt} />);
    expect(h.setText).toHaveBeenCalledTimes(1);
    expect(pickerClicks).not.toHaveBeenCalled();
    expect(sendClicks).not.toHaveBeenCalled();
    // Applying a draft must not touch attachments: the adapter is never called.
    expect(h.addAttachment).not.toHaveBeenCalled();
  });
});

describe('Composer returned draft', () => {
  it('puts a refused submit’s text back in an empty composer, once per id', () => {
    const returned = { id: 'refusal-1', draft: 'check the invoice first' };
    const { rerender } = render(<Composer returnedDraft={returned} />);
    expect(h.setText).toHaveBeenCalledTimes(1);
    expect(h.setText).toHaveBeenCalledWith('check the invoice first');

    rerender(<Composer returnedDraft={{ ...returned }} />);
    expect(h.setText).toHaveBeenCalledTimes(1);

    rerender(<Composer returnedDraft={{ id: 'refusal-2', draft: 'and the receipt' }} />);
    expect(h.setText).toHaveBeenCalledTimes(2);
    expect(h.setText).toHaveBeenLastCalledWith('and the receipt');
  });

  it('keeps what the operator typed since, after the returned text', () => {
    h.auiState.composer = { ...h.auiState.composer, text: 'and this too' };
    render(<Composer returnedDraft={{ id: 'refusal-1', draft: 'check the invoice first' }} />);
    expect(h.setText).toHaveBeenCalledWith('check the invoice first\nand this too');
  });
});
