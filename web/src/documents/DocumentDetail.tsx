import { useEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { useBeforeUnload, useBlocker, useSearchParams } from 'react-router';
import { ArrowLeft, ArrowRight, Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { PageHeading } from '../shell/PageHeading';
import { DetailFields } from './DetailFields';
import { formDiff, formWithDiff, shownOf } from './detailModel';
import { detailNames } from './detailNames';
import { DocumentHistory } from './DocumentHistory';
import { refreshDocuments } from './documentQueries';
import { DocumentContent } from './DocumentContent';
import { DocumentDuplicates } from './DocumentDuplicates';
import { DocumentNotes } from './DocumentNotes';
import { DocumentPreview } from './DocumentPreview';
import { DocumentSimilar } from './DocumentSimilar';
import {
  fetchDocument,
  isEmptyDiff,
  patchDocument,
  reviewDocument,
  errorMessage,
  type DocumentDetail as Detail,
  type FieldsDiff,
} from './documentsApi';
import { trashDocument, type TrashedDocument } from './trashApi';
import { useDocumentLists } from './useDocumentLists';
import { fetchNeighbors, type DocumentNeighbor } from './documentNeighbors';
import { readDocumentQuery } from './documentRoute';
import { useWideView } from './useWideView';
import { useCapabilities } from '@/admin/useAdmin';
import { ariaKeys, useShortcuts } from '@/lib/shortcuts';
import { PreviewCloseGuardContext } from '@/chat/artifacts/renderers/previewCloseGuardContext';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { ResizablePanelGroup, ResizablePanel, ResizableHandle } from '@/components/ui/resizable';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';

export interface DocumentDetailProps {
  readonly id: string;
  readonly onClose: () => void;
  readonly onOpen: (id: string, offset?: number) => void;
  /** The document went to the trash: the page leaves it and offers the undo. */
  readonly onTrashed: (doc: TrashedDocument) => void;
}
const EMPTY_DIFF: FieldsDiff = { set: [], remove: [] };

export function DocumentDetail({ id, ...navigation }: DocumentDetailProps) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const detail = useQuery({
    queryKey: ['document', identityId, id],
    enabled: !!identityId,
    queryFn: ({ signal }) => fetchDocument(id, signal),
  });
  if (detail.data)
    return (
      <DetailPage
        key={`${identityId}:${id}`}
        doc={detail.data}
        identity={identityId}
        {...navigation}
      />
    );
  return (
    <div className="grid flex-1 place-content-center justify-items-center gap-3 p-6 text-sm">
      <p role={detail.isError ? 'alert' : 'status'}>
        {t(detail.isError ? 'documents.detail.loadFailed' : 'documents.detail.loading')}
      </p>
      {detail.isError && (
        <Button variant="outline" onClick={navigation.onClose}>
          {t('documents.detail.back')}
        </Button>
      )}
    </div>
  );
}

function DetailPage({
  doc,
  identity,
  onClose,
  onOpen,
  onTrashed,
}: Omit<DocumentDetailProps, 'id'> & { readonly doc: Detail; readonly identity: string }) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const lists = useDocumentLists();
  const [params] = useSearchParams();
  const search = params.toString();
  const neighbors = useQuery({
    queryKey: ['documents', identity, 'neighbors', doc.id, search],
    queryFn: ({ signal }) => fetchNeighbors(doc.id, readDocumentQuery(search), signal),
  });
  const [diff, setDiff] = useState<FieldsDiff>(EMPTY_DIFF);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [fileDirty, setFileDirty] = useState(false);
  // The document as it stood when a saved change could not be read back: nothing is left to save,
  // and the page keeps what was saved until the document is read again.
  const [unread, setUnread] = useState<Detail | null>(null);
  if (unread && unread !== doc) {
    setUnread(null);
    setDiff(EMPTY_DIFF);
  }
  const [tab, setTab] = useState('details');
  const wide = useWideView('(max-width: 1023px)');
  const [pending, setPending] = useState<(() => void) | null>(null);
  const allowNavigation = useRef(false);
  const inFlight = useRef(false);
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
  const blocker = useBlocker(() => !allowNavigation.current && (dirty || fileDirty || busy));
  useBeforeUnload((event) => {
    if (dirty || fileDirty || busy) event.preventDefault();
  });
  const shown = detailNames(lists.names, lists.customFields, t, i18n.language);
  const asking = pending !== null || blocker.state === 'blocked';

  const refresh = () =>
    Promise.all([
      client.invalidateQueries({ queryKey: ['document', identity, doc.id] }),
      refreshDocuments(client, identity),
      client.invalidateQueries({ queryKey: ['documents-content', identity, doc.id] }),
    ]);
  const run = (work: (signal: AbortSignal) => Promise<void>) => {
    const signal = lifetime.current?.signal;
    if (!signal || signal.aborted || inFlight.current) return;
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
    if (neighbor) onOpen(neighbor.id, neighbor.offset);
    else onClose();
  };
  const guarded = (action: () => void) => {
    if (busy) return;
    if (dirty || fileDirty)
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
    if (next && fileDirty) setPending(() => work);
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
  const canSave = dirty && !busy && !lists.failed;
  const step = (to: 'previous' | 'next') => {
    const target = neighbors.data?.[to];
    if (busy || !target) return;
    guarded(() => {
      go(target);
    });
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
    back: () => {
      guarded(onClose);
    },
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

  return (
    <section aria-label={doc.file_name} className="flex h-full min-h-0 flex-col bg-bg">
      <header className="flex shrink-0 flex-wrap items-center gap-3 border-b border-border px-4 py-3">
        <div className="min-w-0 flex-1 basis-60">
          <button
            type="button"
            onClick={() => {
              guarded(onClose);
            }}
            className="inline-flex min-h-[44px] items-center gap-1 text-sm text-info"
            aria-keyshortcuts={ariaKeys('documents.detail', 'back')}
          >
            <ArrowLeft aria-hidden className="size-4" />
            {t('documents.detail.back')}
          </button>
          <PageHeading
            title={doc.file_name}
            className="truncate font-display text-xl font-semibold"
          >
            {doc.file_name}
          </PageHeading>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button
            variant="outline"
            aria-label={t('documents.detail.previous')}
            aria-keyshortcuts={ariaKeys('documents.detail', 'previous')}
            disabled={busy || !neighbors.data?.previous}
            onClick={() => {
              step('previous');
            }}
          >
            <ArrowLeft aria-hidden className="size-4" />
          </Button>
          <Button
            variant="outline"
            aria-label={t('documents.detail.next')}
            aria-keyshortcuts={ariaKeys('documents.detail', 'next')}
            disabled={busy || !neighbors.data?.next}
            onClick={() => {
              step('next');
            }}
          >
            <ArrowRight aria-hidden className="size-4" />
          </Button>
          <Button
            variant="ghost"
            disabled={!dirty || busy}
            onClick={() => {
              setDiff(EMPTY_DIFF);
            }}
          >
            {t('documents.detail.undo')}
          </Button>
          <Button
            variant="outline"
            disabled={!canSave}
            aria-keyshortcuts={ariaKeys('documents.detail', 'save')}
            onClick={() => {
              save(false);
            }}
          >
            {t('documents.detail.save')}
          </Button>
          <Button
            disabled={busy || neighbors.isPending || neighbors.isError || lists.failed}
            onClick={() => {
              save(true);
            }}
          >
            {t('documents.detail.reviewNext')}
          </Button>
          <Button
            variant="outline"
            aria-label={t('documents.trash.moveToTrash')}
            title={t('documents.trash.moveToTrash')}
            disabled={busy}
            className="text-danger"
            onClick={toTrash}
          >
            <Trash2 aria-hidden className="size-4" />
          </Button>
        </div>
      </header>
      {error && (
        <p role="alert" className="px-4 py-2 text-sm text-danger">
          {error}
        </p>
      )}
      {neighbors.isError && (
        <p role="alert" className="px-4 py-2 text-sm">
          {t('documents.detail.navigationFailed')}{' '}
          <Button
            variant="outline"
            onClick={() => {
              void neighbors.refetch();
            }}
          >
            {t('documents.workspace.retry')}
          </Button>
        </p>
      )}
      {lists.failed && (
        <p role="alert" className="px-4 py-2 text-sm">
          {t('documents.detail.listsFailed')}{' '}
          <Button variant="outline" onClick={lists.retry}>
            {t('documents.detail.retryLists')}
          </Button>
        </p>
      )}
      <PreviewCloseGuardContext.Provider value={{ setUnsaved: setFileDirty, held: false }}>
        <Tabs
          value={wide && tab === 'preview' ? 'details' : tab}
          onValueChange={setTab}
          className="min-h-0 flex-1 gap-0"
        >
          <TabsList className="mx-4 my-2 max-w-[calc(100%-2rem)] shrink-0 overflow-x-auto">
            <TabsTrigger value="details">{t('documents.detail.details')}</TabsTrigger>
            <TabsTrigger value="content">{t('documents.detail.content')}</TabsTrigger>
            <TabsTrigger value="history">{t('documents.detail.history')}</TabsTrigger>
            <TabsTrigger value="similar">{t('documents.detail.similar')}</TabsTrigger>
            <TabsTrigger value="notes">{t('documents.detail.notes')}</TabsTrigger>
            <TabsTrigger value="preview" className="lg:hidden">
              {t('documents.detail.preview')}
            </TabsTrigger>
          </TabsList>
          <ResizablePanelGroup orientation="horizontal" className="min-h-0 flex-1">
            <ResizablePanel
              defaultSize="35%"
              minSize={wide ? '280px' : tab === 'preview' ? '0%' : '100%'}
              maxSize={wide || tab !== 'preview' ? '100%' : '0%'}
            >
              <div
                className="h-full overflow-y-auto p-4"
                inert={!wide && tab === 'preview'}
                aria-hidden={!wide && tab === 'preview'}
              >
                <TabsContent value="content">
                  <DocumentContent id={doc.id} identity={identity} />
                </TabsContent>
                <TabsContent value="history">
                  <DocumentHistory doc={doc} names={shown} />
                </TabsContent>
                <TabsContent value="notes">
                  <DocumentNotes id={doc.id} />
                </TabsContent>
                <TabsContent value="similar">
                  <DocumentSimilar id={doc.id} />
                </TabsContent>
                <TabsContent value="details">
                  <p className="mb-4 break-all text-xs text-text-muted">
                    {t('documents.detail.storedFilename')}: {doc.file_name}
                  </p>
                  <DocumentDuplicates duplicates={doc.duplicates} />
                  {lists.settled ? (
                    <DetailFields
                      doc={doc}
                      form={form}
                      onChange={(next) => {
                        setUnread(null);
                        setDiff(formDiff(doc, next, diff));
                      }}
                      lists={lists.lists}
                      customFields={lists.customFields}
                      names={shown}
                      busy={busy || lists.failed}
                    />
                  ) : (
                    <p role="status">{t('documents.detail.loading')}</p>
                  )}
                </TabsContent>
              </div>
            </ResizablePanel>
            <ResizableHandle withHandle className="hidden lg:flex" />
            <ResizablePanel
              defaultSize="65%"
              minSize={wide ? '320px' : tab === 'preview' ? '100%' : '0%'}
              maxSize={wide || tab === 'preview' ? '100%' : '0%'}
            >
              <TabsContent
                value="preview"
                forceMount
                hidden={!wide && tab !== 'preview'}
                className="h-full"
                inert={!wide && tab !== 'preview'}
                aria-hidden={!wide && tab !== 'preview'}
              >
                <DocumentPreview doc={doc} />
              </TabsContent>
            </ResizablePanel>
          </ResizablePanelGroup>
        </Tabs>
      </PreviewCloseGuardContext.Provider>
      <ConfirmDialog
        open={asking}
        onOpenChange={(open) => {
          if (!open) cancel();
        }}
        title={t('documents.detail.unsavedTitle')}
        description={t('documents.detail.unsavedBody')}
        cancelLabel={t('documents.detail.stay')}
        confirmLabel={t('documents.detail.discard')}
        onConfirm={discard}
      />
    </section>
  );
}
