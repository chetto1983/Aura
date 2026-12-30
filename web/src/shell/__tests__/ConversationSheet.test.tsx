import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { VoiceModeContext, type VoiceModeState } from '../../chat/voice/voiceModeContext';
import { ConversationSheet } from '../ConversationSheet';

const calls: string[] = [];
const onClose = () => calls.push('close');
const onShareOpen = () => calls.push('share');
const onShowList = () => calls.push('artifacts');
const toggleVoiceMode = vi.fn(() => calls.push('voice'));

beforeEach(() => {
  calls.length = 0;
});

function mount({ voice = true, on = false, share = true } = {}) {
  const state = {
    caps: { tts: voice, stt: voice },
    voiceMode: on,
    toggleVoiceMode,
  } as unknown as VoiceModeState;
  render(
    <VoiceModeContext.Provider value={state}>
      <ConversationSheet
        open
        onClose={onClose}
        onShareOpen={share ? onShareOpen : undefined}
        onShowList={onShowList}
      />
    </VoiceModeContext.Provider>,
  );
}

describe('ConversationSheet', () => {
  it.each([
    ['Voice mode off', 'voice'],
    ['Share conversation', 'share'],
    ['Artifacts', 'artifacts'],
  ])('does %s after closing', (name, call) => {
    mount();
    fireEvent.click(screen.getByRole('button', { name }));
    expect(calls).toEqual(['close', call]);
  });

  it('says whether voice mode is on', () => {
    mount({ on: true });
    expect(screen.getByRole('button', { name: 'Voice mode on' }).getAttribute('aria-pressed')).toBe(
      'true',
    );
  });

  it('offers no voice without both legs', () => {
    mount({ voice: false });
    expect(screen.queryByRole('button', { name: /Voice mode/ })).toBeNull();
  });

  it('offers no share where the chat cannot be shared, and the other rows stay', () => {
    mount({ share: false });
    // The handle and the closing cross have no words.
    const rows = screen.getAllByRole('button').map((row) => row.textContent);
    expect(rows.filter((words) => words !== '')).toEqual(['Voice mode off', 'Artifacts']);
  });
});
