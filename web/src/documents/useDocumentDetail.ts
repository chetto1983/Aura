import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { useBeforeUnload, useBlocker, useLocation } from 'react-router';
import { useTranslation } from 'react-i18next';
import { formDiff, formWithDiff, shownOf, type DetailForm } from './detailModel';
import { refreshDocuments } from './documentQueries';
import type { DocumentNeighbor } from './documentNeighbors';
import {
  errorMessage,
  isEmptyDiff,
  fetchDocument,
  patchDocument,
  reviewDocument,
  saveTitle,
  titleRefusal,
  type DocumentDetail,
  type FieldsDiff,
  type TitleRefusal,
} from './documentsApi';
import { titleOf } from './documentsModel';
import { hideMoved } from './movedAway';
import { trashDocument, type TrashedDocument } from './trashApi';
import type { DocumentListsState } from './useDocumentLists';
import type { usePlace } from './useListPlace';
import { questionWords, type WayOn } from './unsavedWords';
import { HttpError } from '@/api/json';
import { useShortcuts } from '@/lib/shortcuts';

const EMPTY_DIFF: FieldsDiff = { set: [], remove: [] };

/** For this long after a paper has come by a press, another press was meant for the one before: the
 * buttons stand at the same place. */
const JUST_COME_MS = 600;

export interface DetailNavigation {
  readonly onClose: () => void;
  readonly onOpen: (id: string, offset?: number) => void;
  /** The open document has another address: the page stays, and Back does not lead to the old one. */
  readonly onRenamed: (id: string) => void;
  /** The document went to the trash: the page leaves it and offers the undo. */
  readonly onTrashed: (doc: TrashedDocument) => void;
}

/** The papers still to check are what the server's inbox holds: filled, and not confirmed. */
export function isWaiting(doc: DocumentDetail): boolean {
  return doc.fill === 'filled' && doc.reviewed_at === undefined && doc.unreadable === undefined;
}

/** keptTitle says whether a document surely has the title it had, after saveTitle failed with err: the
 * server answered that it did not change it, and the document is still at its address. */
async function keptTitle(id: string, err: unknown, signal: AbortSignal): Promise<boolean> {
  if (!(err instanceof HttpError) || ['', 'title_unsettled'].includes(err.reason)) return false;
  return fetchDocument(id, signal).then(
    () => true,
    () => false,
  );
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
  onRenamed,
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
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const [diff, setDiff] = useState<FieldsDiff>(EMPTY_DIFF);
  const [typedTitle, setTypedTitle] = useState<string | null>(null);
  const [titleRefused, setTitleRefused] = useState<TitleRefusal>();
  // Nobody could say whether the last title was taken: the document may be at another address.
  const [titleUnsure, setTitleUnsure] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [fileDirty, setFileDirty] = useState(false);
  // The document as it stood when a saved change could not be read back: nothing is left to save,
  // and the page keeps what was saved until the document is read again.
  const [unread, setUnread] = useState<DocumentDetail | null>(null);
  if (unread && unread.id === doc.id && unread !== doc) {
    setUnread(null);
    setDiff(EMPTY_DIFF);
  }
  // The new address of a document just renamed. Until the page is on it, it shows what was typed.
  const [renamedTo, setRenamedTo] = useState<{ id: string; read: boolean } | null>(null);
  if (renamedTo?.id === doc.id) {
    setRenamedTo(null);
    setTypedTitle(null);
    setTitleUnsure(false);
    if (renamedTo.read) setDiff(EMPTY_DIFF);
  }
  const [pending, setPending] = useState<{ way: WayOn; go: () => void } | null>(null);
  const allowNavigation = useRef(false);
  // A step back in the history arrives later than the call that asked for it, so the pass it was
  // given holds until the address has changed.
  const { key: address } = useLocation();
  useEffect(() => {
    allowNavigation.current = false;
  }, [address]);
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
  const fieldsDirty = !unread && !isEmptyDiff(change);
  const newTitle = (typedTitle ?? '').trim();
  const titleDirty = typedTitle !== null && newTitle !== titleOf(doc.file_name);
  const dirty = fieldsDirty || titleDirty;
  // What "Va bene, avanti" does not save itself.
  const noteDirty = noteDraft.trim() !== '';
  const besides = fileDirty || noteDirty;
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
  /** freely changes the address without the question. */
  const freely = (action: () => void) => {
    allowNavigation.current = true;
    action();
  };
  const guarded = (action: () => void) => {
    if (busy) return;
    if (dirty || besides)
      setPending({
        way: 'leave',
        go: () => {
          freely(action);
        },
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
      if (!fieldsDirty) throw err;
      return t('documents.detail.savedNotConfirmed', { message: errorMessage(err) });
    }
  };
  /** rename gives the file the typed title. It answers the document's new id, or what to tell the person
   * when the title was not taken: it stays in its field. */
  const rename = async (signal: AbortSignal) => {
    try {
      return { to: await saveTitle(doc.id, newTitle, signal), problem: '', unsure: false };
    } catch (err) {
      const refused = titleRefusal(err);
      const unsure = !refused && !(await keptTitle(doc.id, err, signal));
      if (!signal.aborted) {
        setTitleRefused(refused);
        setTitleUnsure(unsure);
      }
      const failed = t(`documents.detail.${unsure ? 'titleUnsure' : 'titleFailed'}`);
      return { to: undefined, problem: refused ? '' : failed, unsure };
    }
  };
  /** follow takes the page to the renamed document's address, with all it holds, and answers the
   * document there and whether it could be read. */
  const follow = async (id: string, fileName: string, signal: AbortSignal) => {
    const read = await fetchDocument(id, signal).catch(() => undefined);
    const folder = doc.source_key.slice(0, doc.source_key.lastIndexOf('/') + 1);
    const now = read ?? { ...doc, id, file_name: fileName, source_key: folder + fileName };
    client.setQueryData(['document', identity, id], now);
    const places = ['documents', identity, 'neighbors'];
    for (const [key, place] of client.getQueriesData({ queryKey: [...places, doc.id] }))
      client.setQueryData([...places, id, ...key.slice(places.length + 1)], place);
    if (!signal.aborted) {
      setRenamedTo({ id, read: read !== undefined });
      freely(() => {
        onRenamed(id);
      });
      await refreshDocuments(client, identity);
    }
    return { now, read: read !== undefined };
  };
  const save = (next: boolean) => {
    const work = () => {
      run(async (signal) => {
        const active = () => !signal.aborted;
        if (fieldsDirty) await patchDocument(doc.id, change, signal);
        if (!active()) return;
        const unconfirmed = next ? await confirm(signal) : '';
        if (!active()) return;
        const renamed = titleDirty ? await rename(signal) : undefined;
        if (!active()) return;
        const refused = renamed !== undefined && renamed.to === undefined;
        if (next && unconfirmed === '' && !refused) {
          setDiff(EMPTY_DIFF);
          freely(() => {
            go(neighbors.data?.next);
          });
          void refresh();
          return;
        }
        const but = refused && !renamed.unsure && (fieldsDirty || next);
        const rest = but ? t('documents.detail.restSaved') : '';
        // That the title may have changed is said even beside another word on the same press.
        const told = renamed?.unsure
          ? [unconfirmed, renamed.problem].filter(Boolean).join(' ')
          : unconfirmed || [renamed?.problem, rest].filter(Boolean).join(' ');
        setError(told);
        let page = { now: doc, read: false };
        if (renamed?.to) page = await follow(renamed.to.id, renamed.to.file_name, signal);
        else {
          await refresh();
          page.read = client.getQueryState(['document', identity, doc.id])?.status === 'success';
          if (active() && page.read) setDiff(EMPTY_DIFF);
        }
        // What was typed stays while the page could not read the document again: the old value under
        // "the change is saved" would say it is not.
        if (active() && !page.read && fieldsDirty) {
          setUnread(page.now);
          setError(told || t('documents.detail.savedNotRead'));
        }
      });
    };
    // Ask before any metadata/review request: cancel must leave both drafts untouched.
    if (next ? besides : titleDirty && fileDirty)
      setPending({ way: next ? 'next' : 'save', go: work });
    else work();
  };
  const toTrash = () => {
    guarded(() => {
      run(async (signal) => {
        const trashed = await trashDocument(doc.id);
        hideMoved(client, identity, [trashed]);
        if (signal.aborted) return;
        freely(() => {
          onTrashed(trashed);
        });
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
    else pending?.go();
  };

  return {
    form,
    titleUnsure,
    title: {
      value: typedTitle ?? titleOf(doc.file_name),
      refused: titleRefused,
      onChange: (title: string) => {
        setTypedTitle(title);
        setTitleRefused(undefined);
      },
      onEnter: () => {
        if (canSave) save(false);
      },
    },
    change: (next: DetailForm) => {
      setUnread(null);
      setDiff(formDiff(doc, next, diff));
    },
    undo: () => {
      setDiff(EMPTY_DIFF);
      setTypedTitle(null);
      setTitleRefused(undefined);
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
    question: {
      asking: pending !== null || blocker.state === 'blocked',
      ...questionWords(
        t,
        i18n.language,
        pending?.way ?? 'leave',
        { fields: fieldsDirty, title: titleDirty, note: noteDirty, file: fileDirty },
        busy,
      ),
      cancel,
      discard,
    },
  };
}

export type DetailState = ReturnType<typeof useDocumentDetail>;
