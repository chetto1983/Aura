import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { VoiceStage } from './VoiceStage';
import type { VoicePhase } from './voiceSessionMachine';
import { AURA_LOOPS } from '@/chat/avatar/loops';
import { setAnimate } from '@/theme/animate';

// The stage carries the live microphone level as ONE custom property for the halo, and
// hands the phase to Aura's loop. A bad sample must not blow up the layout.

const level = () => screen.getByTestId('voice-stage').style.getPropertyValue('--voice-level');

const posters = () =>
  [...screen.getByTestId('voice-stage').querySelectorAll('video')].map((v) => v.poster);
const sources = () =>
  [...screen.getByTestId('voice-stage').querySelectorAll('video')].map((v) =>
    v.getAttribute('src'),
  );

describe('VoiceStage', () => {
  beforeEach(() => {
    vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue();
    vi.spyOn(HTMLMediaElement.prototype, 'pause').mockReturnValue();
  });
  afterEach(() => {
    setAnimate(true);
    vi.restoreAllMocks();
  });

  it.each<VoicePhase>(['idle', 'listening', 'transcribing', 'thinking', 'speaking', 'error'])(
    'publishes the %s phase and shows the loop of its own',
    (phase) => {
      render(<VoiceStage phase={phase} level={0.5} />);
      expect(screen.getByTestId('voice-stage').dataset.phase).toBe(phase);
      expect(new Set(sources())).toEqual(new Set([AURA_LOOPS[phase].video]));
      expect(level()).toBe('0.5');
      expect(screen.getByTestId('voice-stage').hasAttribute('data-still')).toBe(false);
    },
  );

  it('stands still when the person has switched the animations off', () => {
    setAnimate(false);
    render(<VoiceStage phase="speaking" level={0} />);
    expect(sources()).toEqual([null, null]);
    expect(posters().every((url) => url.endsWith(AURA_LOOPS.speaking.poster))).toBe(true);
    // The halo is told too: voice.css does not breathe it.
    expect(screen.getByTestId('voice-stage').hasAttribute('data-still')).toBe(true);
  });

  it('clamps the level onto the stage and survives a non-finite sample', () => {
    const { rerender } = render(<VoiceStage phase="listening" level={4} />);
    expect(level()).toBe('1');
    rerender(<VoiceStage phase="listening" level={-2} />);
    expect(level()).toBe('0');
    rerender(<VoiceStage phase="listening" level={Number.NaN} />);
    expect(level()).toBe('0');
  });
});
