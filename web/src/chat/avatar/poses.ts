import awaitingApproval from './poses/awaiting-approval.webp';
import error from './poses/error.webp';
import idle from './poses/idle.webp';
import listening from './poses/listening.webp';
import needsInput from './poses/needs-input.webp';
import queued from './poses/queued.webp';
import speaking from './poses/speaking.webp';
import success from './poses/success.webp';
import thinking from './poses/thinking.webp';
import transcribing from './poses/transcribing.webp';
import working from './poses/working.webp';

// The poses Aura ships, 440×460 with the feet on one baseline. A pose ships only once a
// surface renders it. Lists rather than records: every consumer walks them, none looks one up.

const SOURCES = [
  ['idle', idle],
  ['listening', listening],
  ['transcribing', transcribing],
  ['thinking', thinking],
  ['speaking', speaking],
  ['working', working],
  ['awaiting-approval', awaitingApproval],
  ['needs-input', needsInput],
  ['queued', queued],
  ['success', success],
  ['error', error],
] as const;

export type AvatarPose = (typeof SOURCES)[number][0];

export interface PoseSource {
  readonly name: AvatarPose;
  readonly src: string;
}

export const AVATAR_POSES: readonly PoseSource[] = SOURCES.map(([name, src]) => ({ name, src }));

/** The voice overlay's phases, one pose each. */
export const VOICE_POSES = [
  'idle',
  'listening',
  'transcribing',
  'thinking',
  'speaking',
  'error',
] as const satisfies readonly AvatarPose[];
