import error from './poses/error.webp';
import idle from './poses/idle.webp';
import listening from './poses/listening.webp';
import speaking from './poses/speaking.webp';
import thinking from './poses/thinking.webp';
import transcribing from './poses/transcribing.webp';

// The poses Aura ships, 440×460 with the feet on one baseline (public/brand/src/avatar/).
// A surface ships only the poses it renders; the next ones land with the task that uses them.
// Pairs rather than a record: every consumer walks the whole list, none looks one up.

export const AVATAR_POSE_SOURCES = [
  ['idle', idle],
  ['listening', listening],
  ['transcribing', transcribing],
  ['thinking', thinking],
  ['speaking', speaking],
  ['error', error],
] as const;

export type AvatarPose = (typeof AVATAR_POSE_SOURCES)[number][0];
