import type { CSSProperties } from 'react';
import { AVATAR_POSES, type AvatarPose } from './poses';

// AuraAvatar — Aura drawn in the pose of the agent's state. Presentational: it takes the
// pose and draws it; avatar.css moves it per pose.
//
// Every pose the surface renders is in the DOM from the first render and only one is shown,
// so a pose change is a CSS crossfade over an image already decoded, never a fetch
// mid-sentence. The poses share one frame and one baseline, which is what lets them sit
// stacked without the figure jumping. `crop="head"` shows each pose's face in a disc, placed
// by the square build.py found from its eyes, so the disc needs no image of its own.
//
// aria-hidden on purpose: every surface that shows Aura says the state in words beside it.

export interface AuraAvatarProps {
  readonly pose: AvatarPose;
  /** The poses this surface renders; `pose` is one of them. */
  readonly poses: readonly AvatarPose[];
  readonly crop?: 'figure' | 'head';
}

export function AuraAvatar({ pose, poses, crop = 'figure' }: AuraAvatarProps) {
  return (
    <div
      className="aura-avatar"
      data-pose={pose}
      data-crop={crop}
      data-testid="aura-avatar"
      aria-hidden="true"
    >
      <div className="aura-avatar__figure">
        {AVATAR_POSES.filter(({ name }) => poses.includes(name)).map(({ name, src, head }) => (
          <img
            key={name}
            src={src}
            alt=""
            width={440}
            height={460}
            draggable={false}
            className="aura-avatar__pose"
            data-pose={name}
            data-active={name === pose ? '' : undefined}
            style={
              crop === 'head'
                ? ({
                    '--head-x': head.x,
                    '--head-y': head.y,
                    '--head-size': head.size,
                  } as CSSProperties)
                : undefined
            }
          />
        ))}
      </div>
    </div>
  );
}
