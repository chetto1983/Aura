import { useCallback, useEffect, useMemo, useReducer, useState, type RefObject } from 'react';
import { readUnsent, writeUnsent } from '../../unsentText';
import {
  PIN_CAPS,
  isPickerEnd,
  modeMessage,
  parsePick,
  pinsMessage,
  type Pin,
  type PinPick,
} from './pinProtocol';

type NumberedPick = PinPick & { readonly n: number };

/** One version's pins. */
interface PinsState {
  readonly assetId: string;
  readonly picks: readonly NumberedPick[];
  /** The panel numbers the pins: 1, 2, … in order, never reused while the list lives. */
  readonly next: number;
  readonly notes: Readonly<Record<number, string>>;
}

type PinsAction =
  | { readonly type: 'add'; readonly pick: PinPick }
  | { readonly type: 'note'; readonly n: number; readonly note: string }
  | { readonly type: 'remove'; readonly n: number }
  | { readonly type: 'clear' }
  | { readonly type: 'show'; readonly pins: PinsState };

const noPins = (assetId: string): PinsState => ({ assetId, picks: [], next: 1, notes: {} });

const pinsKey = (assetId: string) => `pins.${assetId}`;

function isPinsState(value: unknown): value is PinsState {
  return (
    typeof value === 'object' &&
    value !== null &&
    'picks' in value &&
    Array.isArray(value.picks) &&
    'next' in value &&
    typeof value.next === 'number' &&
    'notes' in value &&
    typeof value.notes === 'object' &&
    value.notes !== null
  );
}

/** The pins a version was left with, unsent: they stay with it until they are sent or removed. */
function keptPins(assetId: string): PinsState {
  try {
    const kept: unknown = JSON.parse(readUnsent(pinsKey(assetId)));
    return isPinsState(kept) ? { ...kept, assetId } : noPins(assetId);
  } catch {
    return noPins(assetId);
  }
}

function keepPins(state: PinsState): void {
  writeUnsent(pinsKey(state.assetId), state.picks.length === 0 ? '' : JSON.stringify(state));
}

export function hasUnsentPins(assetId: string): boolean {
  return keptPins(assetId).picks.length > 0;
}

function reducePins(state: PinsState, action: PinsAction): PinsState {
  switch (action.type) {
    case 'add':
      return state.picks.length >= PIN_CAPS.pins
        ? state
        : {
            ...state,
            picks: [...state.picks, { ...action.pick, n: state.next }],
            next: state.next + 1,
          };
    case 'note':
      return {
        ...state,
        notes: { ...state.notes, [action.n]: action.note.slice(0, PIN_CAPS.note) },
      };
    case 'remove':
      return {
        ...state,
        picks: state.picks.filter((pick) => pick.n !== action.n),
        notes: Object.fromEntries(
          Object.entries(state.notes).filter(([n]) => n !== String(action.n)),
        ),
      };
    case 'clear':
      return noPins(state.assetId);
    case 'show':
      return action.pins;
  }
}

/** The pins of the artifact version `assetId` in `frame`, kept in sync with the picker inside it.
 *  Another version shows its own, out of comment mode. */
export function usePins(frame: RefObject<HTMLIFrameElement | null>, assetId: string) {
  const [state, dispatch] = useReducer(reducePins, assetId, keptPins);
  const [commenting, setCommenting] = useState(false);
  // Pins point into one version's document.
  const shown = state.assetId === assetId ? state : keptPins(assetId);
  if (shown !== state) {
    dispatch({ type: 'show', pins: shown });
    setCommenting(false);
  }
  const { picks, notes } = shown;

  useEffect(() => {
    keepPins(state);
  }, [state]);

  // The frame's origin is opaque, so '*' is the only target that reaches it.
  const post = useCallback(
    (message: object) => {
      frame.current?.contentWindow?.postMessage(message, '*');
    },
    [frame],
  );

  useEffect(() => {
    post(modeMessage(commenting));
  }, [commenting, post]);

  useEffect(() => {
    post(pinsMessage(picks));
  }, [picks, post]);

  // A load is a fresh picker that knows nothing: tell it the mode and the pins again. The viewer
  // is lazy, so the frame mounts after this effect runs; load does not bubble, but it does pass
  // the document in the capture phase.
  useEffect(() => {
    const onLoad = (event: Event) => {
      if (frame.current === null || event.target !== frame.current) return;
      post(modeMessage(commenting));
      post(pinsMessage(picks));
    };
    document.addEventListener('load', onLoad, true);
    return () => {
      document.removeEventListener('load', onLoad, true);
    };
  }, [commenting, frame, picks, post]);

  // Only the panel frame's own window speaks for the picker, and only while commenting.
  useEffect(() => {
    if (!commenting) return;
    const onMessage = (event: MessageEvent) => {
      const own = frame.current?.contentWindow;
      if (own === null || own === undefined || event.source !== own) return;
      if (isPickerEnd(event.data)) {
        setCommenting(false);
        return;
      }
      const pick = parsePick(event.data);
      if (pick !== null) dispatch({ type: 'add', pick });
    };
    window.addEventListener('message', onMessage);
    return () => {
      window.removeEventListener('message', onMessage);
    };
  }, [commenting, frame]);

  const pins: readonly Pin[] = useMemo(
    () => picks.map((pick) => ({ ...pick, note: notes[pick.n] ?? '' })),
    [picks, notes],
  );

  const setNote = useCallback((n: number, note: string) => {
    dispatch({ type: 'note', n, note });
  }, []);

  const remove = useCallback((n: number) => {
    dispatch({ type: 'remove', n });
  }, []);

  const clear = useCallback(() => {
    // Now, not in the effect: sending them closes a phone's panel, and the view goes with it.
    keepPins(noPins(assetId));
    dispatch({ type: 'clear' });
  }, [assetId]);

  return { pins, commenting, setCommenting, setNote, remove, clear };
}
