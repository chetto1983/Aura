import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import {
  bulkDiff,
  heldInFacets,
  heldInRows,
  NO_PENDING,
  valueState,
  type BulkPending,
  type ValueState,
} from './bulkModel';
import {
  bulkApply,
  CountChangedError,
  errorMessage,
  fetchDocument,
  isEmptyDiff,
  type DocumentRow,
  type DocumentsFilter,
  type Facets,
  type FilterField,
} from './documentsApi';
import { refreshDocuments } from './documentQueries';
import { hideMoved, movedKeys } from './movedAway';
import { idsInFilter, trashEach, type TrashOutcome } from './trashPicked';
import { useTrashRefresh } from './useTrashSelection';
import type { SelectionApi } from './documentsCellContext';
import { useCapabilities } from '@/admin/useAdmin';
import { HttpError } from '@/api/json';
import { useCloseRequest } from '@/shell/useCloseRequest';

/** The documents ticked, or every document of the filter minus the ones unticked. */
type Selection =
  | { readonly kind: 'ids'; readonly rows: ReadonlyMap<string, DocumentRow> }
  | { readonly kind: 'filter'; readonly exclude: readonly string[] }
  | null;

interface ConfirmState {
  readonly open: boolean;
  readonly expected: number;
  readonly changedCount: number | null;
  /** The picked documents found no longer there, when a write was refused for them. */
  readonly gone: number;
  readonly error: string;
  readonly busy: boolean;
}

const CLOSED: ConfirmState = {
  open: false,
  expected: 0,
  changedCount: null,
  gone: 0,
  error: '',
  busy: false,
};

/** How many picked documents are read at a time: a browser's own connections to one server. */
const READS_AT_ONCE = 6;

/** missingAmong is which of these documents the library no longer holds. It reads them a few at a
 * time, and stops once the answer is no longer wanted. */
async function missingAmong(
  ids: readonly string[],
  wanted: () => boolean,
): Promise<ReadonlySet<string>> {
  const gone = new Set<string>();
  for (let from = 0; from < ids.length && wanted(); from += READS_AT_ONCE) {
    await Promise.all(
      ids.slice(from, from + READS_AT_ONCE).map((id) =>
        fetchDocument(id).catch((error: unknown) => {
          if (error instanceof HttpError && error.status === 404) gone.add(id);
        }),
      ),
    );
  }
  return gone;
}

/** without is a selection that no longer names the given documents. */
function without(selection: Selection, gone: ReadonlySet<string>): Selection {
  if (selection === null) return null;
  if (selection.kind === 'filter') {
    return { kind: 'filter', exclude: selection.exclude.filter((id) => !gone.has(id)) };
  }
  const rows = new Map([...selection.rows].filter(([id]) => !gone.has(id)));
  return rows.size === 0 ? null : { kind: 'ids', rows };
}

interface BulkEditInput {
  readonly rows: readonly DocumentRow[];
  readonly total: number;
  readonly filter: DocumentsFilter;
  readonly facets: Facets;
  /** recount reads the filter's counts again, and rejects when they could not be read. */
  readonly recount: () => Promise<void>;
  /** The picked documents went to the trash, as many as could: the page offers to bring them back. */
  readonly onTrashed: (outcome: TrashOutcome) => void;
}

/**
 * useBulkEdit holds a bulk edit from selection to write: the selection mode, what is selected, what
 * the operator touched, the confirmation, and the request. A changed filter empties the selection
 * and keeps the mode; leaving the mode (the cross, Escape, Back, a written change) empties it too. A filter selection carries the count the operator
 * confirmed, and a changed count asks again with the new one. The values a filter selection
 * clears come from its facets, so selecting the whole filter and a changed count both count it
 * again first: the page may have held its counts while the operator turned pages.
 */
export function useBulkEdit(input: BulkEditInput) {
  const { rows, total, filter, facets, recount, onTrashed } = input;
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const queryClient = useQueryClient();
  const [selecting, setSelecting] = useState(false);
  const [selection, setSelection] = useState<Selection>(null);
  const [pending, setPending] = useState<BulkPending>(NO_PENDING);
  const [confirm, setConfirm] = useState<ConfirmState>(CLOSED);
  const [counting, setCounting] = useState(false);
  const [trashing, setTrashing] = useState(false);
  /** The papers of a whole filter, waiting for the person's yes. */
  const [asked, setAsked] = useState<readonly string[] | null>(null);
  // Which move to the trash is wanted: the cross, and leaving the page, outdate it.
  const moveRun = useRef(0);
  const moving = useRef(false);
  useEffect(
    () => () => {
      moveRun.current++;
    },
    [],
  );
  const refreshTrash = useTrashRefresh(identityId);
  // Which select-all the counts answer: a clear or a newer select-all outdates an older one.
  const selectRun = useRef(0);
  // Which write the dialog waits for: closing it, leaving the mode or a newer write outdates it.
  const writeRun = useRef(0);
  const resultKey = JSON.stringify(filter);
  const [selectedResult, setSelectedResult] = useState(resultKey);
  if (selectedResult !== resultKey) {
    setSelectedResult(resultKey);
    setSelection(null);
    setPending(NO_PENDING);
    setConfirm(CLOSED);
    setCounting(false);
    setAsked(null);
  }
  useEffect(() => {
    selectRun.current++;
    writeRun.current++;
  }, [resultKey]);

  const count =
    selection === null
      ? 0
      : selection.kind === 'ids'
        ? selection.rows.size
        : total - selection.exclude.length;

  const startSelecting = useCallback(() => {
    setSelecting(true);
  }, []);

  const stopSelecting = useCallback(() => {
    setSelecting(false);
    setSelection(null);
    setPending(NO_PENDING);
    setConfirm(CLOSED);
    setAsked(null);
    moveRun.current++;
    selectRun.current++;
    writeRun.current++;
    setCounting(false);
  }, []);
  // Android's Back leaves the mode, as it closes any other layer.
  useCloseRequest(selecting, stopSelecting);

  const isSelected = useCallback(
    (id: string) =>
      selection !== null &&
      (selection.kind === 'ids' ? selection.rows.has(id) : !selection.exclude.includes(id)),
    [selection],
  );

  const toggle = useCallback((row: DocumentRow) => {
    setSelection((current) => {
      if (current?.kind === 'filter') {
        const exclude = current.exclude.includes(row.id)
          ? current.exclude.filter((id) => id !== row.id)
          : [...current.exclude, row.id];
        return { kind: 'filter', exclude };
      }
      const next = new Map(current?.rows ?? []);
      if (next.has(row.id)) next.delete(row.id);
      else next.set(row.id, row);
      return next.size === 0 ? null : { kind: 'ids', rows: next };
    });
  }, []);

  const onPage = rows.filter((row) => isSelected(row.id)).length;
  const pageState: SelectionApi['pageState'] =
    rows.length > 0 && onPage === rows.length ? 'all' : onPage > 0 ? 'some' : 'none';

  const selectionApi = useMemo<SelectionApi>(
    () => ({
      isSelected,
      toggle,
      pageState,
      morePages: total > rows.length,
      togglePage: () => {
        for (const row of rows) {
          if ((pageState === 'all') === isSelected(row.id)) toggle(row);
        }
      },
    }),
    [isSelected, toggle, pageState, rows, total],
  );

  const selectedRows = selection?.kind === 'ids' ? [...selection.rows.values()] : [];
  const stateOf = (field: FilterField, id: string): { state: ValueState; count: number } => {
    if (selection?.kind === 'ids') return valueState(selectedRows, field, id);
    const held = Math.min(facets[field]?.[id] ?? 0, count);
    return { state: held === 0 ? 'none' : held >= count ? 'all' : 'some', count: held };
  };
  const diff = bulkDiff(
    pending,
    selection?.kind === 'ids' ? heldInRows(selectedRows) : heldInFacets(facets),
  );

  // A document trashed or renamed since it was picked refuses the whole write. It leaves the
  // selection, and the operator is told: to confirm what is left, or that nothing was changed.
  async function dropMissing(wanted: () => boolean): Promise<boolean> {
    if (selection?.kind !== 'ids') return false;
    const gone = await missingAmong([...selection.rows.keys()], wanted);
    if (!wanted()) return true;
    if (gone.size === 0) return false;
    const left = selection.rows.size - gone.size;
    setSelection((current) => without(current, gone));
    await refreshDocuments(queryClient, identityId);
    if (wanted()) setConfirm({ ...CLOSED, open: true, expected: left, gone: gone.size });
    return true;
  }

  async function send(expected: number) {
    if (selection === null) return;
    setConfirm((c) => ({ ...c, busy: true, error: '' }));
    const run = ++writeRun.current;
    const wanted = () => writeRun.current === run;
    try {
      await bulkApply(
        selection.kind === 'ids'
          ? { kind: 'ids', ids: [...selection.rows.keys()] }
          : { kind: 'filter', filter, exclude: selection.exclude, expectedCount: expected },
        diff,
      );
      stopSelecting();
      await refreshDocuments(queryClient, identityId);
      await queryClient.invalidateQueries({ queryKey: ['documents-review'] });
    } catch (error) {
      if (error instanceof CountChangedError) {
        if (selection.kind === 'filter') {
          const gone = await missingAmong(selection.exclude, wanted);
          if (wanted() && gone.size > 0) setSelection((current) => without(current, gone));
        }
        try {
          await recount();
        } catch {
          // recount's error is internal English: the operator reads the library's own failure.
          const message = t('documents.loadFailed');
          setConfirm((c) => ({
            ...c,
            busy: false,
            error: t('documents.bulk.failed', { message }),
          }));
          return;
        }
        if (wanted()) {
          setConfirm({ ...CLOSED, open: true, expected: error.count, changedCount: error.count });
        }
        return;
      }
      if (error instanceof HttpError && error.status === 404 && (await dropMissing(wanted))) return;
      const message = errorMessage(error);
      setConfirm((c) => ({ ...c, busy: false, error: t('documents.bulk.failed', { message }) }));
    }
  }

  async function move(ids: readonly string[]) {
    moving.current = true;
    setTrashing(true);
    const run = moveRun.current;
    const outcome = await trashEach(
      ids,
      () => moveRun.current === run,
      (doc) => {
        hideMoved(queryClient, identityId, [doc]);
      },
    );
    moving.current = false;
    setTrashing(false);
    // A selection started since the move was stopped is the person's own.
    if (moveRun.current === run) stopSelecting();
    onTrashed(outcome);
    await refreshTrash();
  }

  async function trashPicked() {
    if (selection === null || moving.current) return;
    if (selection.kind === 'ids') {
      await move([...selection.rows.keys()]);
      return;
    }
    moving.current = true;
    setTrashing(true);
    const run = moveRun.current;
    let all: readonly string[] | undefined;
    try {
      all = await idsInFilter(filter, new Set(movedKeys(queryClient, identityId)));
    } catch {
      // The filter's documents could not be listed: none is touched.
    }
    moving.current = false;
    setTrashing(false);
    if (moveRun.current !== run) return;
    if (all === undefined) {
      stopSelecting();
      onTrashed({ moved: [], failed: count });
      return;
    }
    if (all.length !== total) {
      await recount().catch(() => undefined);
      onTrashed({ moved: [], failed: 0, changed: true });
      return;
    }
    const ids = all.filter((id) => !selection.exclude.includes(id));
    // More than the page shows: the person has not seen them all, so the number is asked.
    const onPageIds = new Set(rows.map((row) => row.id));
    if (ids.some((id) => !onPageIds.has(id))) setAsked(ids);
    else await move(ids);
  }

  return {
    selecting,
    startSelecting,
    stopSelecting,
    selectionApi,
    bar: {
      canClearCustom: selection?.kind === 'ids',
      count,
      filterTotal: selection?.kind === 'ids' && total > count ? total : null,
      onSelectFilter: () => {
        const ticked = selection;
        const whole: Selection = { kind: 'filter', exclude: [] };
        setSelection(whole);
        const run = ++selectRun.current;
        setCounting(true);
        // The values to clear are the counts' own: until they are read again nothing applies, and
        // when they cannot be, the whole filter is not selected.
        recount().then(
          () => {
            if (selectRun.current === run) setCounting(false);
          },
          () => {
            if (selectRun.current !== run) return;
            setCounting(false);
            setSelection((current) => (current?.kind === 'filter' ? ticked : current));
          },
        );
        setPending((current) => ({
          ...current,
          custom: Object.fromEntries(
            Object.entries(current.custom ?? {}).filter(([, value]) => value !== null),
          ),
        }));
      },
      onClear: stopSelecting,
      canTrash: count > 0 && !trashing && !counting,
      onTrash: () => {
        void trashPicked();
      },
      stateOf,
      pending,
      onPendingChange: setPending,
      canApply:
        !trashing &&
        count > 0 &&
        !counting &&
        !isEmptyDiff(diff) &&
        !Object.values(pending.custom ?? {}).some(
          (value) => typeof value === 'string' && !value.trim(),
        ),
      onApply: () => {
        setConfirm({ ...CLOSED, open: true, expected: count });
      },
    },
    trashAsk: {
      open: asked !== null,
      count: asked?.length ?? 0,
      onCancel: () => {
        setAsked(null);
      },
      onConfirm: () => {
        setAsked(null);
        if (asked && !moving.current) void move(asked);
      },
    },
    confirm: {
      open: confirm.open,
      onOpenChange: (open: boolean) => {
        if (open) return;
        writeRun.current++;
        setConfirm(CLOSED);
      },
      pending,
      count: confirm.expected,
      changedCount: confirm.changedCount,
      gone: confirm.gone,
      error: confirm.error,
      busy: confirm.busy,
      onConfirm: () => {
        void send(confirm.expected);
      },
    },
  };
}
