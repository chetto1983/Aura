import type { CSSProperties } from 'react';
import type { VoicePhase } from './voiceSessionMachine';
import { AuraLoop } from '@/chat/avatar/AuraLoop';
import { useAnimateAura } from '@/theme/animate';

// VoiceStage — Aura in the loop of the voice phase, over a halo that swells with the
// microphone. The level rides ONE inline custom property, so the browser animates the
// halo off it; a class per loudness band would rewrite class lists ~16 times a second and
// still quantize the swell into steps. The halo swells, never the figure: a character
// that inflates with every syllable reads as a glitch.

export interface VoiceStageProps {
  readonly phase: VoicePhase;
  /** 0..1 microphone level. Clamped here so a bad sample cannot blow up the layout. */
  readonly level: number;
}

export function VoiceStage({ phase, level }: VoiceStageProps) {
  const still = !useAnimateAura();
  const clamped = Number.isFinite(level) ? Math.min(1, Math.max(0, level)) : 0;
  return (
    <div
      className="voice-stage"
      data-phase={phase}
      data-still={still || undefined}
      data-testid="voice-stage"
      style={{ '--voice-level': clamped } as CSSProperties}
    >
      <AuraLoop state={phase} still={still} />
    </div>
  );
}
