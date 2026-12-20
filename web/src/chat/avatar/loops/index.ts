import type { PresenceState } from '../../presence/presenceState';
import awaitingApprovalPoster from './awaiting-approval.webp';
import awaitingApprovalVideo from './awaiting-approval.mp4';
import errorPoster from './error.webp';
import errorVideo from './error.mp4';
import idlePoster from './idle.webp';
import idleVideo from './idle.mp4';
import needsInputPoster from './needs-input.webp';
import needsInputVideo from './needs-input.mp4';
import queuedPoster from './queued.webp';
import queuedVideo from './queued.mp4';
import successPoster from './success.webp';
import successVideo from './success.mp4';
import workingPoster from './working.webp';
import workingVideo from './working.mp4';

// The chat presence's 3D loops, one per state: the MP4 and its frame 0 (the poster the disc
// shows until the loop plays, and where idle rests). Cut by scripts/cut-presence-posters.py.

export const PRESENCE_LOOPS: Readonly<Record<PresenceState, { video: string; poster: string }>> = {
  idle: { video: idleVideo, poster: idlePoster },
  working: { video: workingVideo, poster: workingPoster },
  'awaiting-approval': { video: awaitingApprovalVideo, poster: awaitingApprovalPoster },
  'needs-input': { video: needsInputVideo, poster: needsInputPoster },
  queued: { video: queuedVideo, poster: queuedPoster },
  success: { video: successVideo, poster: successPoster },
  error: { video: errorVideo, poster: errorPoster },
};
