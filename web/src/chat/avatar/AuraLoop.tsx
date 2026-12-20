import { useEffect, useRef, useState } from 'react';
import type { PresenceState } from '../presence/presenceState';
import { PRESENCE_LOOPS } from './loops';

// AuraLoop — Aura in 3D: the loop of the presence state, in a round box. Two stacked <video>
// layers, as Muse's player does (spec 2026-12-20-cockpit-3d-presence-design.md): a state
// change loads the back layer (its poster, then its MP4) and the layer fades in only once it
// is `playing`, so the disc never shows an empty frame. Idle plays once and rests on its
// poster; every other state loops. `still`, or reduced motion, shows posters and sets no src.
// A video that errors or whose play() is refused still takes the front: with its poster and
// no motion, which is better than the old state kept on screen under a new label. A play()
// whose layer was retargeted to a newer state is neither: that state's own play decides.
//
// No timers and no listeners of its own: React owns the video events, so an unmount mid-fade
// leaves nothing behind. aria-hidden on purpose: the line beside the disc says the state.

type Layer = 0 | 1;

interface View {
  readonly slots: readonly [PresenceState, PresenceState];
  readonly front: Layer;
  /** The back layer while it loads, until its `playing`. */
  readonly pending: Layer | null;
}

const REDUCED_MOTION = '(prefers-reduced-motion: reduce)';

function otherLayer(layer: Layer): Layer {
  return layer === 0 ? 1 : 0;
}

function withSlot(slots: View['slots'], layer: Layer, state: PresenceState): View['slots'] {
  return layer === 0 ? [state, slots[1]] : [slots[0], state];
}

function usePrefersReducedMotion(): boolean {
  const [reduced, setReduced] = useState(
    () => typeof window.matchMedia === 'function' && window.matchMedia(REDUCED_MOTION).matches,
  );
  useEffect(() => {
    if (typeof window.matchMedia !== 'function') return undefined;
    const query = window.matchMedia(REDUCED_MOTION);
    const onChange = () => {
      setReduced(query.matches);
    };
    query.addEventListener('change', onChange);
    return () => {
      query.removeEventListener('change', onChange);
    };
  }, []);
  return reduced;
}

/** The view that shows `state`: the swap is cancelled, or the back layer starts loading it. */
function retarget(view: View, state: PresenceState, still: boolean): View {
  if (view.slots[view.front] === state) {
    // A settled back layer keeps the video it holds: rewriting its slot would request it again.
    return view.pending === null
      ? view
      : { slots: [state, state], front: view.front, pending: null };
  }
  if (still) return { slots: [state, state], front: view.front, pending: null };
  const back = otherLayer(view.front);
  if (view.pending === back && view.slots[back] === state) return view;
  return { slots: withSlot(view.slots, back, state), front: view.front, pending: back };
}

export interface AuraLoopProps {
  readonly state: PresenceState;
  /** Posters only, no playback; the operator's "animate Aura" switch feeds it. */
  readonly still?: boolean;
}

export function AuraLoop({ state, still = false }: AuraLoopProps) {
  const reduced = usePrefersReducedMotion();
  const posterOnly = still || reduced;
  const [view, setView] = useState<View>({ slots: [state, state], front: 0, pending: null });
  const refs = useRef<[HTMLVideoElement | null, HTMLVideoElement | null]>([null, null]);

  // Adjusted during render, not in an effect (react.dev, "Adjusting some state when a prop
  // changes"): the back layer's src is set in the same commit as the state it carries.
  const next = retarget(view, state, posterOnly);
  if (next !== view) setView(next);

  const playing = view.pending ?? view.front;
  const playingState = view.slots[playing];
  useEffect(() => {
    const [first, second] = refs.current;
    if (posterOnly) {
      first?.pause();
      second?.pause();
      return;
    }
    const video = refs.current[playing];
    if (video === null) return;
    if (!video.paused && !video.ended) return;
    // A layer reused after a pause resumes mid-loop otherwise.
    video.currentTime = 0;
    Promise.resolve(video.play()).catch(() => {
      // Decided by the layer's state, not the error's name: a reload for a newer state changed
      // the slot (its own play decides), any other refusal or interruption leaves it as asked.
      setView((current) =>
        current.pending === playing && current.slots[playing] === playingState
          ? { ...current, front: playing, pending: null }
          : current,
      );
    });
  }, [playing, playingState, posterOnly]);

  const takeFront = (layer: Layer) => {
    setView((current) =>
      current.pending === layer ? { ...current, front: layer, pending: null } : current,
    );
  };

  // The layer that gave up the front stops decoding as soon as the new one shows.
  useEffect(() => {
    refs.current[otherLayer(view.front)]?.pause();
  }, [view.front]);

  return (
    <span className="aura-loop" aria-hidden="true">
      {([0, 1] as const).map((layer) => {
        const loop = PRESENCE_LOOPS[view.slots[layer]];
        return (
          <video
            key={layer}
            ref={(element) => {
              refs.current[layer] = element;
            }}
            className="aura-loop__layer"
            data-front={view.front === layer}
            poster={loop.poster}
            src={posterOnly ? undefined : loop.video}
            loop={view.slots[layer] !== 'idle'}
            muted
            playsInline
            preload="auto"
            disablePictureInPicture
            onPlaying={() => {
              takeFront(layer);
            }}
            onError={() => {
              takeFront(layer);
            }}
            onEnded={(event) => {
              if (view.slots[layer] !== 'idle') return;
              event.currentTarget.pause();
              event.currentTarget.currentTime = 0;
            }}
          />
        );
      })}
    </span>
  );
}
