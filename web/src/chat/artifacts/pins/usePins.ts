import { useCallback, useEffect, useMemo, useReducer, useState, type RefObject } from 'react';
import { readUnsent, writeUnsent } from '../../unsentText';
import {
  PIN_CAPS,
  isPickerEnd,
  modeMessage,
  parseOpen,
  parsePick,
  parsePlace,
  pinsMessage,
  type Pin,
  type PinPick,
  type PinPlace,
} from './pinProtocol';

type NumberedPick = PinPick & { readonly n: number };

/** What a person asks to change in one version, not sent yet. */
interface PinsState {
  readonly assetId: string;
  readonly picks: readonly NumberedPick[];
  readonly notes: Readonly<Record<number, string>>;
  /** The change asked for the whole page. */
  readonly page: string;
  /** The pin whose box is open: the one pin that may have no words yet. */
  readonly active: number | null;
  /** The chat did not take them at the last send. */
  readonly refused: boolean;
}

type PinsAction =
  | { readonly type: 'add'; readonly pick: PinPick }
  | { readonly type: 'open'; readonly n: number | null }
  | { readonly type: 'note'; readonly n: number; readonly note: string }
  | { readonly type: 'page'; readonly note: string }
  | { readonly type: 'remove'; readonly n: number }
  | { readonly type: 'refuse' }
  | { readonly type: 'back'; readonly sent: PinsState }
  | { readonly type: 'clear' }
  | { readonly type: 'show'; readonly pins: PinsState };

const noPins = (assetId: string): PinsState => ({
  assetId,
  picks: [],
  notes: {},
  page: '',
  active: null,
  refused: false,
});

const pinsKey = (assetId: string) => `pins.${assetId}`;

const isRecord = (value: unknown): value is Readonly<Record<string, unknown>> =>
  typeof value === 'object' && value !== null;

const written = (note: string | undefined): boolean => (note ?? '').trim() !== '';

/** The words a version was left with, unsent: they stay with it until they are sent or removed. */
function keptPins(assetId: string): PinsState {
  try {
    const kept: unknown = JSON.parse(readUnsent(pinsKey(assetId)));
    if (!isRecord(kept) || !Array.isArray(kept.picks) || !isRecord(kept.notes)) {
      return noPins(assetId);
    }
    // Closed, so that a pin the panel's earlier version kept with no words goes too.
    return withOpen(
      {
        ...noPins(assetId),
        picks: kept.picks as readonly NumberedPick[],
        notes: kept.notes as PinsState['notes'],
        page: typeof kept.page === 'string' ? kept.page : '',
      },
      null,
    );
  } catch {
    return noPins(assetId);
  }
}

function keepPins({ assetId, picks, notes, page }: PinsState): void {
  const kept = picks.filter((pick) => written(notes[pick.n]));
  const empty = kept.length === 0 && !written(page);
  writeUnsent(pinsKey(assetId), empty ? '' : JSON.stringify({ picks: kept, notes, page }));
}

/** `sent` and what was written `since`, which takes the numbers after. */
function joined(sent: PinsState, since: PinsState): PinsState {
  const after = Math.max(0, ...sent.picks.map((pick) => pick.n));
  const notes = since.picks.map((pick) => [pick.n + after, since.notes[pick.n] ?? ''] as const);
  return {
    assetId: sent.assetId,
    picks: [...sent.picks, ...since.picks.map((pick) => ({ ...pick, n: pick.n + after }))],
    notes: { ...sent.notes, ...Object.fromEntries(notes) },
    page: [sent.page, since.page].filter(written).join('\n'),
    active: since.active === null ? null : since.active + after,
    refused: true,
  };
}

/** The panels on screen: each takes back the changes of the version it shows. */
const views = new Set<(sent: PinsState) => boolean>();

/** Changes the chat took and could not deliver: unsent again, ahead of any written since. */
function giveBack(state: PinsState): void {
  const sent = withOpen(state, null);
  const taken = [...views].map((view) => view(sent));
  if (!taken.includes(true)) keepPins(joined(sent, keptPins(sent.assetId)));
}

export function hasUnsentPins(assetId: string): boolean {
  const { picks, page } = keptPins(assetId);
  return picks.length > 0 || written(page);
}

/** Opens `active`, or closes the open box: a pin left with no words goes. */
function withOpen(state: PinsState, active: number | null): PinsState {
  return {
    ...state,
    active,
    picks: state.picks.filter((pick) => pick.n === active || written(state.notes[pick.n])),
  };
}

function reducePins(state: PinsState, action: PinsAction): PinsState {
  switch (action.type) {
    case 'add': {
      const { picks, ...rest } = withOpen(state, null);
      if (picks.length >= PIN_CAPS.pins) return { ...rest, picks };
      const n = Math.max(0, ...picks.map((pick) => pick.n)) + 1;
      return {
        ...rest,
        picks: [...picks, { ...action.pick, n }],
        // The number may have been a pin that is gone.
        notes: { ...rest.notes, [n]: '' },
        active: n,
      };
    }
    case 'open':
      if (action.n !== null && !state.picks.some((pick) => pick.n === action.n)) return state;
      return withOpen(state, action.n);
    case 'note':
      return {
        ...state,
        notes: { ...state.notes, [action.n]: action.note.slice(0, PIN_CAPS.note) },
      };
    case 'page':
      return { ...state, page: action.note.slice(0, PIN_CAPS.note) };
    case 'remove':
      return {
        ...state,
        picks: state.picks.filter((pick) => pick.n !== action.n),
        active: state.active === action.n ? null : state.active,
      };
    case 'refuse':
      return { ...state, refused: true };
    case 'back':
      return joined(action.sent, state);
    case 'clear':
      return noPins(state.assetId);
    case 'show':
      return action.pins;
  }
}

/** Where the open pin is in the frame, and how large the frame is. */
export interface OpenPlace extends PinPlace {
  readonly frame: { readonly width: number; readonly height: number };
}

/** The changes asked in the artifact version `assetId` in `frame`, kept in sync with the picker
 *  inside it. Another version shows its own, with no box open. */
export function usePins(frame: RefObject<HTMLIFrameElement | null>, assetId: string) {
  const [state, dispatch] = useReducer(reducePins, assetId, keptPins);
  const [commenting, setCommenting] = useState(false);
  const [place, setPlace] = useState<OpenPlace | null>(null);
  // Pins point into one version's document.
  const shown = state.assetId === assetId ? state : keptPins(assetId);
  if (shown !== state) {
    dispatch({ type: 'show', pins: shown });
    setCommenting(false);
  }
  const { picks, notes, page, active, refused } = shown;

  useEffect(() => {
    keepPins(state);
  }, [state]);

  useEffect(() => {
    const view = (sent: PinsState) => {
      if (sent.assetId !== assetId) return false;
      dispatch({ type: 'back', sent });
      return true;
    };
    views.add(view);
    return () => {
      views.delete(view);
    };
  }, [assetId]);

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
    post(pinsMessage(picks, active));
  }, [active, picks, post]);

  // A load is a fresh picker that knows nothing: tell it the mode and the pins again. The viewer
  // is lazy, so the frame mounts after this effect runs; load does not bubble, but it does pass
  // the document in the capture phase.
  useEffect(() => {
    const onLoad = (event: Event) => {
      if (frame.current === null || event.target !== frame.current) return;
      post(modeMessage(commenting));
      post(pinsMessage(picks, active));
    };
    document.addEventListener('load', onLoad, true);
    return () => {
      document.removeEventListener('load', onLoad, true);
    };
  }, [active, commenting, frame, picks, post]);

  /** Escape, wherever it was pressed: first the open box, then the mode. */
  const stepBack = useCallback(() => {
    if (active === null) setCommenting(false);
    else dispatch({ type: 'open', n: null });
  }, [active]);

  // Only the panel frame's own window speaks for the picker, and only while it has something to say:
  // a pick, a press on a marker or Escape while changing, the place of the open pin at any time.
  useEffect(() => {
    if (!commenting && active === null) return;
    const onMessage = (event: MessageEvent) => {
      const own = frame.current;
      if (own?.contentWindow == null || event.source !== own.contentWindow) return;
      const at = parsePlace(event.data);
      if (at !== null) {
        setPlace({ ...at, frame: { width: own.clientWidth, height: own.clientHeight } });
        return;
      }
      if (!commenting) return;
      if (isPickerEnd(event.data)) {
        stepBack();
        return;
      }
      const pressed = parseOpen(event.data);
      if (pressed !== null) {
        dispatch({ type: 'open', n: pressed === active ? null : pressed });
        return;
      }
      const pick = parsePick(event.data);
      if (pick === null) return;
      // A number is used again: the place known is another part's until the frame answers.
      setPlace(null);
      dispatch({ type: 'add', pick });
    };
    window.addEventListener('message', onMessage);
    return () => {
      window.removeEventListener('message', onMessage);
    };
  }, [active, commenting, frame, stepBack]);

  const pins: readonly Pin[] = useMemo(
    () => picks.map((pick) => ({ ...pick, note: notes[pick.n] ?? '' })),
    [picks, notes],
  );

  const open = useCallback((n: number | null) => {
    dispatch({ type: 'open', n });
  }, []);

  const setNote = useCallback((n: number, note: string) => {
    dispatch({ type: 'note', n, note });
  }, []);

  const setPage = useCallback((note: string) => {
    dispatch({ type: 'page', note });
  }, []);

  const remove = useCallback((n: number) => {
    dispatch({ type: 'remove', n });
  }, []);

  /** Sends what is written: `deliver` says whether the chat takes it, and calls what it is given if
   *  the message then does not get there. */
  const send = (deliver: (undelivered: () => void) => boolean) => {
    const undelivered = () => {
      giveBack(shown);
    };
    if (!deliver(undelivered)) {
      dispatch({ type: 'refuse' });
      return;
    }
    // Now, not in the effect: sending them closes a phone's panel, and the view goes with it.
    keepPins(noPins(assetId));
    dispatch({ type: 'clear' });
    setCommenting(false);
  };

  return {
    pins,
    page,
    active,
    /** Null until the frame says where the open pin is. */
    place: place?.n === active ? place : null,
    commenting,
    setCommenting,
    stepBack,
    open,
    setNote,
    setPage,
    remove,
    refused,
    send,
  };
}
