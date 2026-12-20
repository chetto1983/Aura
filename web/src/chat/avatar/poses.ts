import error from './poses/error.webp';
import idle from './poses/idle.webp';
import listening from './poses/listening.webp';
import speaking from './poses/speaking.webp';
import thinking from './poses/thinking.webp';
import transcribing from './poses/transcribing.webp';

// The poses the voice overlay renders, 440×460 with the feet on one baseline. A pose ships
// only once a surface renders it: the chat header shows the 3D loops (loops/), not these.
// Lists rather than records: every consumer walks them, none looks one up.

const SOURCES = [
  ['idle', idle],
  ['listening', listening],
  ['transcribing', transcribing],
  ['thinking', thinking],
  ['speaking', speaking],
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
