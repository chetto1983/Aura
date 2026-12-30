import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import type { DisplayChildReport } from '../../chat/displays/types';
import { VoiceModeContext, type VoiceModeState } from '../../chat/voice/voiceModeContext';
import { WorkerWatchContext } from '../../chat/workers/workerWatchControls';
import { ConversationSheet } from '../ConversationSheet';

const calls: string[] = [];
const onClose = () => calls.push('close');
const onShareOpen = () => calls.push('share');
const onShowList = () => calls.push('artifacts');
const watchWorker = vi.fn((id: string) => calls.push(`watch ${id}`));
const toggleVoiceMode = vi.fn(() => calls.push('voice'));

beforeEach(() => {
  calls.length = 0;
});

function mount({
  voice = true,
  on = false,
  share = true,
  workers = [] as readonly DisplayChildReport[],
} = {}) {
  const state = {
    caps: { tts: voice, stt: voice },
    voiceMode: on,
    toggleVoiceMode,
  } as unknown as VoiceModeState;
  render(
    <VoiceModeContext.Provider value={state}>
      <WorkerWatchContext.Provider
        value={{
          workers,
          statuses: new Map(),
          registerWorkers: () => () => undefined,
          watchWorker,
          viewReport: () => undefined,
        }}
      >
        <ConversationSheet
          open
          onClose={onClose}
          onShareOpen={share ? onShareOpen : undefined}
          onShowList={onShowList}
        />
      </WorkerWatchContext.Provider>
    </VoiceModeContext.Provider>,
  );
}

const worker = (child_id: string, status: DisplayChildReport['status']) =>
  ({ child_id, status }) as DisplayChildReport;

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

  it('offers no voice without both legs, and no agents while none works', () => {
    mount({ voice: false, workers: [worker('a', 'ok')] });
    expect(screen.queryByRole('button', { name: /Voice mode/ })).toBeNull();
    expect(screen.queryByRole('button', { name: /agent/i })).toBeNull();
  });

  it('offers no share where the chat cannot be shared, and the other rows stay', () => {
    mount({ share: false });
    // The handle and the closing cross have no words.
    const rows = screen.getAllByRole('button').map((row) => row.textContent);
    expect(rows.filter((words) => words !== '')).toEqual(['Voice mode off', 'Artifacts']);
  });

  it('opens the last agent at work', () => {
    mount({ workers: [worker('a', 'running'), worker('b', 'ok')] });
    fireEvent.click(screen.getByRole('button', { name: /Open agent activity.*1 active/ }));
    expect(calls).toEqual(['close', 'watch a']);
  });
});
