import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useBeforeUnload, useBlocker } from 'react-router';
import { useTranslation } from 'react-i18next';
import { formDiff, formWithDiff, shownOf, type DetailForm } from './detailModel';
import { refreshDocuments } from './documentQueries';
import type { DocumentNeighbor } from './documentNeighbors';
import {
  errorMessage,
  isEmptyDiff,
  patchDocument,
  reviewDocument,
  type DocumentDetail,
  type FieldsDiff,
} from './documentsApi';
import { trashDocument, type TrashedDocument } from './trashApi';
import type { DocumentListsState } from './useDocumentLists';
import type { usePlace } from './useListPlace';
import { useShortcuts } from '@/lib/shortcuts';

const EMPTY_DIFF: FieldsDiff = { set: [], remove: [] };

/** For this long after a paper has come by a press, another press was meant for the one before: the
 * buttons stand at the same place. */
const JUST_COME_MS = 600;

export interface DetailNavigation {
  readonly onClose: () => void;
  readonly onOpen: (id: string, offset?: number) => void;
  /** The document went to the trash: the page leaves it and offers the undo. */
  readonly onTrashed: (doc: TrashedDocument) => void;
}

/** The papers still to check are what the server's inbox holds: filled, and not confirmed. */
export function isWaiting(doc: DocumentDetail): boolean {
  return doc.fill === 'filled' && doc.reviewed_at === undefined;
}

/**
 * The state of the open document: what the person changed over what the server holds, the writes, the
 * steps to the papers beside it, and the question before anything unsaved is left.
 */
export function useDocumentDetail({
  doc,
  identity,
  lists,
  neighbors,
  steppedFromRef,
  noteDraft,
  onClose,
  onOpen,
  onTrashed,
}: DetailNavigation & {
  readonly doc: DocumentDetail;
  readonly identity: string;
  readonly lists: DocumentListsState;
  readonly neighbors: ReturnType<typeof usePlace>;
  /** The paper whose "Va bene, avanti" or "Salta" was pressed last. */
  readonly steppedFromRef: { current: string | null };
  /** A note typed and not added yet, which leaving would lose. */
  readonly noteDraft: string;
}) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const [diff, setDiff] = useState<FieldsDiff>(EMPTY_DIFF);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [fileDirty, setFileDirty] = useState(false);
  // The document as it stood when a saved change could not be read back: nothing is left to save,
  // and the page keeps what was saved until the document is read again.
  const [unread, setUnread] = useState<DocumentDetail | null>(null);
  if (unread && unread !== doc) {
    setUnread(null);
    setDiff(EMPTY_DIFF);
  }
  const [pending, setPending] = useState<(() => void) | null>(null);
  const allowNavigation = useRef(false);
  const inFlight = useRef(false);
  // The page stands a moment longer once the next one is asked for: a press there must not count.
  const left = useRef(false);
  const shownAt = useRef(0);
  useEffect(() => {
    shownAt.current = performance.now();
  }, []);
  const lifetime = useRef<AbortController | null>(null);
  useEffect(() => {
    const controller = new AbortController();
    lifetime.current = controller;
    return () => {
      controller.abort();
    };
  }, []);
  const form = formWithDiff(doc, diff);
  // Read against what the document holds now: a field the person cleared may have been filled
  // again since, and what Save sends must still leave it empty.
  const change = formDiff(doc, form, diff);
  const dirty = !unread && !isEmptyDiff(change);
  // What "Va bene, avanti" does not save itself.
  const besides = fileDirty || noteDraft.trim() !== '';
  const blocker = useBlocker(() => !allowNavigation.current && (dirty || besides || busy));
  useBeforeUnload((event) => {
    if (dirty || besides || busy) event.preventDefault();
  });

  const refresh = () =>
    Promise.all([
      client.invalidateQueries({ queryKey: ['document', identity, doc.id] }),
      refreshDocuments(client, identity),
      client.invalidateQueries({ queryKey: ['documents-content', identity, doc.id] }),
    ]);
  const run = (work: (signal: AbortSignal) => Promise<void>) => {
    const signal = lifetime.current?.signal;
    if (!signal || signal.aborted || inFlight.current || left.current) return;
    inFlight.current = true;
    setBusy(true);
    setError('');
    void work(signal)
      .catch((err: unknown) => {
        if (!signal.aborted) setError(t('documents.detail.failed', { message: errorMessage(err) }));
      })
      .finally(() => {
        inFlight.current = false;
        if (!signal.aborted) setBusy(false);
      });
  };
  const go = (neighbor?: DocumentNeighbor) => {
    left.current = true;
    if (neighbor) onOpen(neighbor.id, neighbor.offset);
    else onClose();
  };
  const guarded = (action: () => void) => {
    if (busy) return;
    if (dirty || besides)
      setPending(() => () => {
        allowNavigation.current = true;
        try {
          action();
        } finally {
          allowNavigation.current = false;
        }
      });
    else action();
  };
  /** confirm reviews the page as it stands once the change is saved, and answers what to tell the
   * person when the document is not confirmed. */
  const confirm = async (signal: AbortSignal) => {
    try {
      const seen = shownOf(formWithDiff(doc, change));
      const confirmed = await reviewDocument(doc.id, seen, signal);
      return confirmed ? '' : t('documents.detail.changedMeanwhile');
    } catch (err) {
      if (!dirty) throw err;
      return t('documents.detail.savedNotConfirmed', { message: errorMessage(err) });
    }
  };
  const save = (next: boolean) => {
    const work = () => {
      run(async (signal) => {
        const active = () => !signal.aborted;
        if (dirty) await patchDocument(doc.id, change, signal);
        if (!active()) return;
        const unconfirmed = next ? await confirm(signal) : '';
        if (!active()) return;
        if (next && unconfirmed === '') {
          setDiff(EMPTY_DIFF);
          allowNavigation.current = true;
          try {
            go(neighbors.data?.next);
          } finally {
            allowNavigation.current = false;
          }
          void refresh();
        } else {
          setError(unconfirmed);
          await refresh();
          // What was typed stays while the page could not read the document again: the old value under
          // "the change is saved" would say it is not.
          const read = client.getQueryState(['document', identity, doc.id])?.status === 'success';
          if (active() && read) setDiff(EMPTY_DIFF);
          else if (active() && dirty) {
            setUnread(doc);
            setError(unconfirmed || t('documents.detail.savedNotRead'));
          }
        }
      });
    };
    // Ask before any metadata/review request: cancel must leave both drafts untouched.
    if (next && besides) setPending(() => work);
    else work();
  };
  const toTrash = () => {
    guarded(() => {
      run(async (signal) => {
        const trashed = await trashDocument(doc.id);
        if (signal.aborted) return;
        allowNavigation.current = true;
        try {
          onTrashed(trashed);
        } finally {
          allowNavigation.current = false;
        }
        void refresh();
      });
    });
  };
  /** A press of a button that steps on. The second half of a double press lands on the next paper,
   * which nobody has looked at yet: it does nothing there. */
  const press = (action: () => void) => {
    const { current } = steppedFromRef;
    const come = current !== null && current !== doc.id;
    if (come && performance.now() - shownAt.current < JUST_COME_MS) return;
    steppedFromRef.current = doc.id;
    action();
  };
  const canSave = dirty && !busy && !lists.failed;
  const step = (to: 'previous' | 'next') => {
    const target = neighbors.data?.[to];
    if (busy || !target) return;
    guarded(() => {
      go(target);
    });
  };
  const close = () => {
    guarded(onClose);
  };
  useShortcuts('documents.detail', {
    previous: () => {
      step('previous');
    },
    next: () => {
      step('next');
    },
    save: () => {
      if (canSave) save(false);
    },
    back: close,
  });
  const cancel = () => {
    setPending(null);
    if (blocker.state === 'blocked') blocker.reset();
  };
  const discard = () => {
    setPending(null);
    if (blocker.state === 'blocked') blocker.proceed();
    else pending?.();
  };

  return {
    form,
    change: (next: DetailForm) => {
      setUnread(null);
      setDiff(formDiff(doc, next, diff));
    },
    undo: () => {
      setDiff(EMPTY_DIFF);
    },
    save: () => {
      save(false);
    },
    confirm: () => {
      press(() => {
        save(true);
      });
    },
    skip: () => {
      press(() => {
        guarded(() => {
          go(neighbors.data?.next);
        });
      });
    },
    step,
    close,
    toTrash,
    setFileDirty,
    busy,
    dirty,
    canSave,
    error,
    /** The question before something unsaved is left. */
    question: { asking: pending !== null || blocker.state === 'blocked', cancel, discard },
  };
}

export type DetailState = ReturnType<typeof useDocumentDetail>;
