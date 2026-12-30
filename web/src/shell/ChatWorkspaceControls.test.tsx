import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import '../i18n/i18n';
import { IDLE_CHAT_ACTIVITY, usePublishChatActivity } from '../chat/presence/chatActivity';
import { ChatActivityProvider } from '../chat/presence/ChatActivityProvider';
import { VoiceModeContext, type VoiceModeState } from '../chat/voice/voiceModeContext';
import { QueryWrapper } from '../test/QueryWrapper';
import { ChatWorkspaceControls } from './ChatWorkspaceControls';

// ChatWorkspaceControls.test.tsx — a 37F plan 14 deviation test. The plan's own acceptance
// criteria describe the cluster order as "asserted by their line order in AppShell.tsx", written
// against the pre-3f687e456 floating-overlay cluster that lived directly in AppShell.tsx. That
// cluster is now this component (see ShareShell.tsx's placement note and 37F-14-SUMMARY.md), so
// the order assertion moves here instead — same locked intent
// ([VoiceModeToggle, ShareToggle, ArtifactsToggle]), corrected DOM location.

// Both legs: the hands-free toggle is offered only when the loop can actually run.
const VOICE_ENABLED: VoiceModeState = {
  caps: { tts: true, stt: true },
  voiceMode: false,
  turnWasDictated: false,
  toggleVoiceMode: () => undefined,
  markTurnDictated: () => undefined,
  clearTurnDictated: () => undefined,
};

function RunningChat() {
  usePublishChatActivity({
    ...IDLE_CHAT_ACTIVITY,
    threadId: 't1',
    runThreadId: 't1',
    running: true,
  });
  return null;
}

function renderControls(
  onShareOpen = vi.fn(),
  onArtifactsToggle = vi.fn(),
  running = false,
  activityActive = false,
  onActivityToggle = vi.fn(),
) {
  return render(
    <ChatActivityProvider>
      <VoiceModeContext.Provider value={VOICE_ENABLED}>
        <ChatWorkspaceControls
          artifactsActive={false}
          onArtifactsToggle={onArtifactsToggle}
          activityActive={activityActive}
          onActivityToggle={onActivityToggle}
          onShareOpen={onShareOpen}
        />
      </VoiceModeContext.Provider>
      {running ? <RunningChat /> : null}
    </ChatActivityProvider>,
    { wrapper: QueryWrapper },
  );
}

describe('ChatWorkspaceControls', () => {
  it('mounts the activity disc, then VoiceModeToggle, ShareToggle, ArtifactsToggle in that DOM order', () => {
    const { container } = renderControls();
    const row = container.querySelector('[data-chat-workspace-controls]');
    expect(row).toBeTruthy();
    const buttons = [...(row?.querySelectorAll('button') ?? [])];
    expect(buttons.length).toBe(4);
    expect(buttons[0]?.getAttribute('aria-label')).toBe('Activity');
    expect(buttons[1]?.getAttribute('aria-label')).toBe('Voice mode off');
    expect(buttons[2]?.getAttribute('aria-label')).toBe('Share conversation');
    expect(buttons[3]?.getAttribute('aria-label')).toBe('Toggle the artifacts panel');
  });

  it('wires onShareOpen to the ShareToggle click', () => {
    const onShareOpen = vi.fn();
    renderControls(onShareOpen);
    fireEvent.click(screen.getByRole('button', { name: 'Share conversation' }));
    expect(onShareOpen).toHaveBeenCalledTimes(1);
  });

  it('has no ShareToggle where the chat cannot be shared, and keeps the other two', () => {
    render(
      <ChatActivityProvider>
        <VoiceModeContext.Provider value={VOICE_ENABLED}>
          <ChatWorkspaceControls
            artifactsActive={false}
            onArtifactsToggle={vi.fn()}
            activityActive={false}
            onActivityToggle={vi.fn()}
            onShareOpen={undefined}
          />
        </VoiceModeContext.Provider>
      </ChatActivityProvider>,
      { wrapper: QueryWrapper },
    );
    expect(screen.getAllByRole('button').map((b) => b.getAttribute('aria-label'))).toEqual([
      'Activity',
      'Voice mode off',
      'Toggle the artifacts panel',
    ]);
  });

  it('renders ShareToggle neutral (no share-list data source wired yet)', () => {
    renderControls();
    const button = screen.getByRole('button', { name: 'Share conversation' });
    expect(button.getAttribute('data-shared')).toBe('false');
  });

  it('puts Aura in the centre, saying what the chat it sits over is doing', () => {
    const { container } = renderControls(vi.fn(), vi.fn(), true);
    const row = container.querySelector('[data-chat-workspace-controls]');
    const presence = screen.getByTestId('agent-presence');
    expect(row?.children[0]).toBe(presence);
    expect(presence.dataset.state).toBe('working');
    expect(screen.getByRole('status').textContent).toBe('Working…');
  });

  it('toggles the activity panel from its disc', () => {
    const onActivityToggle = vi.fn();
    renderControls(vi.fn(), vi.fn(), false, false, onActivityToggle);
    fireEvent.click(screen.getByRole('button', { name: 'Activity' }));
    expect(onActivityToggle).toHaveBeenCalledTimes(1);
  });

  it('gives the disc up while the panel shows, and the buttons keep their columns', () => {
    const { container } = renderControls(vi.fn(), vi.fn(), false, true);
    expect(screen.queryByTestId('agent-presence')).toBeNull();
    const row = container.querySelector('[data-chat-workspace-controls]');
    expect(row?.className).toContain('grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)]');
    const voice = screen.getByRole('button', { name: 'Voice mode off' });
    expect(voice.parentElement?.className).toContain('col-start-3');
  });

  it('holds the disc’s footprint while the panel shows, so the row keeps its height', () => {
    const { container } = renderControls(vi.fn(), vi.fn(), false, true);
    const space = container.querySelectorAll('[data-testid="presence-space"]');
    expect(space).toHaveLength(2);
    expect(space[0]?.className).toBe('aura-presence__disc');
    expect(space[0]?.getAttribute('aria-hidden')).toBe('true');
    expect(space[1]?.className).toBe('aura-presence__line');
  });

  it('has no footprint placeholder while the disc shows, whose box has the placeholder’s class', () => {
    renderControls();
    expect(
      screen.getByTestId('agent-presence').querySelector('.aura-presence__disc'),
    ).not.toBeNull();
    expect(screen.queryByTestId('presence-space')).toBeNull();
  });
});
