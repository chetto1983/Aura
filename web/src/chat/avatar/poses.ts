import error from './poses/error.webp';
import idle from './poses/idle.webp';
import listening from './poses/listening.webp';
import speaking from './poses/speaking.webp';
import thinking from './poses/thinking.webp';
import transcribing from './poses/transcribing.webp';

// The poses Aura ships, 440×460 with the feet on one baseline (public/brand/src/avatar/).
// A surface ships only the poses it renders; the next ones land with the task that uses them.

export const AVATAR_SOURCES = { idle, listening, transcribing, thinking, speaking, error } as const;

export type AvatarPose = keyof typeof AVATAR_SOURCES;

export const AVATAR_POSES = Object.keys(AVATAR_SOURCES) as readonly AvatarPose[];
