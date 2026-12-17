import { AVATAR_POSES, AVATAR_SOURCES, type AvatarPose } from './poses';

// AuraAvatar — Aura drawn in the pose of the agent's state. Presentational: it takes the
// pose and draws it; avatar.css moves it per pose.
//
// Every shipped pose is in the DOM from the first render and only one is shown, so a pose
// change is a CSS crossfade over an image already decoded, never a fetch mid-sentence.
// The poses share one frame and one baseline, which is what lets them sit stacked
// without the figure jumping.
//
// aria-hidden on purpose: every surface that shows Aura says the state in words beside it.

export function AuraAvatar({ pose }: { readonly pose: AvatarPose }) {
  return (
    <div className="aura-avatar" data-pose={pose} data-testid="aura-avatar" aria-hidden="true">
      <div className="aura-avatar__figure">
        {AVATAR_POSES.map((name) => (
          <img
            key={name}
            src={AVATAR_SOURCES[name]}
            alt=""
            width={440}
            height={460}
            draggable={false}
            className="aura-avatar__pose"
            data-pose={name}
            data-active={name === pose ? '' : undefined}
          />
        ))}
      </div>
    </div>
  );
}
