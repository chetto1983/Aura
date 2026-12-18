import { useCallback, useEffect, useMemo, useReducer, useState, type RefObject } from 'react';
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

interface Picks {
  readonly picks: readonly NumberedPick[];
  /** The panel numbers the pins: 1, 2, … in order, never reused while the list lives. */
  readonly next: number;
}

type PicksAction =
  | { readonly type: 'add'; readonly pick: PinPick }
  | { readonly type: 'remove'; readonly n: number }
  | { readonly type: 'clear' };

const NO_PICKS: Picks = { picks: [], next: 1 };
const NO_NOTES: Readonly<Record<number, string>> = {};

function reducePicks(state: Picks, action: PicksAction): Picks {
  switch (action.type) {
    case 'add':
      return state.picks.length >= PIN_CAPS.pins
        ? state
        : { picks: [...state.picks, { ...action.pick, n: state.next }], next: state.next + 1 };
    case 'remove':
      return { ...state, picks: state.picks.filter((pick) => pick.n !== action.n) };
    case 'clear':
      return NO_PICKS;
  }
}

/** The pins of the artifact in `frame`, kept in sync with the picker inside it. */
export function usePins(frame: RefObject<HTMLIFrameElement | null>) {
  const [{ picks }, dispatch] = useReducer(reducePicks, NO_PICKS);
  const [notes, setNotes] = useState(NO_NOTES);
  const [commenting, setCommenting] = useState(false);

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
    setNotes((current) => ({ ...current, [n]: note.slice(0, PIN_CAPS.note) }));
  }, []);

  const remove = useCallback((n: number) => {
    dispatch({ type: 'remove', n });
    setNotes((current) =>
      Object.fromEntries(Object.entries(current).filter(([k]) => k !== String(n))),
    );
  }, []);

  const clear = useCallback(() => {
    dispatch({ type: 'clear' });
    setNotes(NO_NOTES);
  }, []);

  return { pins, commenting, setCommenting, setNote, remove, clear };
}
