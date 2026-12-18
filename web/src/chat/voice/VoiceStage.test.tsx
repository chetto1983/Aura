import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { VoiceStage } from './VoiceStage';
import type { VoicePhase } from './voiceSessionMachine';

// The stage carries the live microphone level as ONE custom property for the halo, and
// hands the phase to Aura's pose. A bad sample must not blow up the layout.

const level = () => screen.getByTestId('voice-stage').style.getPropertyValue('--voice-level');

describe('VoiceStage', () => {
  it.each<VoicePhase>(['idle', 'listening', 'transcribing', 'thinking', 'speaking', 'error'])(
    'publishes the %s phase and shows the matching pose',
    (phase) => {
      render(<VoiceStage phase={phase} level={0.5} />);
      expect(screen.getByTestId('voice-stage').dataset.phase).toBe(phase);
      expect(screen.getByTestId('aura-avatar').dataset.pose).toBe(phase);
      expect(level()).toBe('0.5');
    },
  );

  it('clamps the level onto the stage and survives a non-finite sample', () => {
    const { rerender } = render(<VoiceStage phase="listening" level={4} />);
    expect(level()).toBe('1');
    rerender(<VoiceStage phase="listening" level={-2} />);
    expect(level()).toBe('0');
    rerender(<VoiceStage phase="listening" level={Number.NaN} />);
    expect(level()).toBe('0');
  });
});
