import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { DetailActions } from './DetailActions';
import { DetailFields } from './DetailFields';
import { detailNames } from './detailNames';
import { DocumentContent } from './DocumentContent';
import { DetailPhoneBar, StepArrows, WayBack } from './DocumentDetailHeader';
import { DocumentDetailMore, type MorePanel } from './DocumentDetailMore';
import { DocumentDuplicates } from './DocumentDuplicates';
import { DocumentHistory } from './DocumentHistory';
import { DocumentNotes } from './DocumentNotes';
import { DocumentPreview } from './DocumentPreview';
import { DocumentSimilar } from './DocumentSimilar';
import { titleOf } from './documentsModel';
import { fetchDocument, type DocumentDetail as Detail } from './documentsApi';
import { editorOf } from './paperKind';
import { isWaiting, useDocumentDetail, type DetailNavigation } from './useDocumentDetail';
import { useDocumentLists } from './useDocumentLists';
import { useListName, usePlace } from './useListPlace';
import { useCapabilities } from '@/admin/useAdmin';
import { HttpError } from '@/api/json';
import { PreviewCloseGuardContext } from '@/chat/artifacts/renderers/previewCloseGuardContext';
import { SaveFileLink } from '@/chat/artifacts/SaveFileLink';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';
import { ResizablePanelGroup, ResizablePanel, ResizableHandle } from '@/components/ui/resizable';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs';
import { directURL } from '@/files/filesApi';
import { cn } from '@/lib/utils';
import { usePhoneShell } from '@/shell/breakpoints';

const TABS = ['details', 'content', 'notes', 'history'] as const;

/** A tool over the paper, on a computer. */
const TOOL =
  'inline-flex h-[44px] min-w-[44px] shrink-0 items-center justify-center gap-2 rounded-full bg-surface px-3.5 text-sm font-semibold text-text shadow-sm outline-none hover:bg-surface-2 focus-visible:ring-2 focus-visible:ring-ring disabled:opacity-60';

/** On a phone the two sides are one page that scrolls: the paper stays where it is and the fields go
 * over it. The elements are the same on both, so that a window made narrow closes no editor. */
const PHONE_PAGE = [
  // Chrome's Tab and TalkBack follow what is seen: the paper, then the fields.
  // No bar in the phone's frame, in a narrow window too: one that came with "Salva" shifted the page.
  'max-md:!flex-col max-md:!overflow-y-auto max-md:[reading-flow:flex-visual] max-md:![scrollbar-width:none]',
  'max-md:[&>[data-panel]]:!max-h-none max-md:[&>[data-panel]]:!flex-none max-md:[&>[data-panel]>div]:!max-h-none max-md:[&>[data-panel]>div]:!overflow-visible',
  'max-md:[&>[data-panel]:first-of-type>div]:!grid max-md:[&>[data-panel]:first-of-type]:relative max-md:[&>[data-panel]:first-of-type]:z-[3] max-md:[&>[data-panel]:first-of-type]:!grow',
  'max-md:[&>[data-panel]:last-of-type]:sticky max-md:[&>[data-panel]:last-of-type]:top-0 max-md:[&>[data-panel]:last-of-type]:-order-1 max-md:[&>[data-panel]:last-of-type]:!h-[43dvh]',
].join(' ');

export function DocumentDetail({
  id,
  ...navigation
}: DetailNavigation & {
  readonly id: string;
}) {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const detail = useQuery({
    queryKey: ['document', identityId, id],
    enabled: !!identityId,
    queryFn: ({ signal }) => fetchDocument(id, signal),
  });
  const steppedFromRef = useRef<string | null>(null);
  // A renamed document has another id and is the same page: a note half written stays on it.
  const [renamed, setRenamed] = useState<{ from: string; id: string; page: string } | null>(null);
  // The address changes a moment after the answer: until then it is still the one it came from.
  const page = renamed && (renamed.id === id || renamed.from === id) ? renamed.page : id;
  const gone = detail.error instanceof HttpError && detail.error.status === 404;
  if (detail.data)
    return (
      <DetailPage
        key={`${identityId}:${page}`}
        doc={detail.data}
        gone={gone}
        identity={identityId}
        steppedFromRef={steppedFromRef}
        {...navigation}
        onRenamed={(to) => {
          setRenamed({ from: id, id: to, page });
          navigation.onRenamed(to);
        }}
      />
    );
  return (
    <Opening
      identity={identityId}
      onBack={navigation.onClose}
      text={t(`documents.detail.${gone ? 'gone' : detail.isError ? 'loadFailed' : 'loading'}`)}
      failed={detail.isError}
    />
  );
}

/** The page before its document is there, or when it cannot be: the way back works. */
function Opening({
  identity,
  onBack,
  text,
  failed,
}: {
  readonly identity: string;
  readonly onBack: () => void;
  readonly text: string;
  readonly failed: boolean;
}) {
  const phone = usePhoneShell();
  const list = { name: useListName(identity), place: '' };
  return (
    <div className="flex h-full min-h-0 flex-col bg-surface-3 text-sm md:flex-row">
      {phone ? (
        <DetailPhoneBar list={list} onBack={onBack} />
      ) : (
        <div className="w-[330px] shrink-0 border-r border-border bg-surface px-6 pt-4">
          <WayBack list={list} onBack={onBack} />
        </div>
      )}
      <p role={failed ? 'alert' : 'status'} className="m-auto p-6 text-center">
        {text}
      </p>
    </div>
  );
}

function DetailPage({
  doc,
  gone,
  identity,
  steppedFromRef,
  ...navigation
}: DetailNavigation & {
  readonly doc: Detail;
  /** Deleted elsewhere since it was read here. */
  readonly gone: boolean;
  readonly identity: string;
  readonly steppedFromRef: { current: string | null };
}) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const phone = usePhoneShell();
  const lists = useDocumentLists();
  const neighbors = usePlace(doc.id, identity);
  const [note, setNote] = useState('');
  const detail = useDocumentDetail({
    doc,
    identity,
    lists,
    neighbors,
    steppedFromRef,
    noteDraft: note,
    ...navigation,
  });
  const { busy } = detail;
  const [tab, setTab] = useState<string>('details');
  const [editing, setEditing] = useState(false);
  const [full, setFull] = useState(false);
  const [missing, setMissing] = useState('');
  const fileGone = missing === doc.source_key;
  // The next paper opens with its fields, not with a wait.
  const nextId = neighbors.data?.next?.id;
  useEffect(() => {
    if (nextId === undefined) return;
    client
      .query({
        queryKey: ['document', identity, nextId],
        queryFn: ({ signal }) => fetchDocument(nextId, signal),
      })
      .catch(() => undefined);
  }, [client, identity, nextId]);

  const names = detailNames(lists.names, lists.customFields, t, i18n.language);
  const { position, total } = neighbors.data ?? {};
  const list = {
    name: useListName(identity),
    place:
      position === undefined || total === undefined
        ? ''
        : t('documents.detail.place', { at: position + 1, total }),
  };
  const title = titleOf(doc.file_name);
  const download = directURL(`/${doc.source_key}`, true);
  const panel = (which: MorePanel): ReactNode => {
    if (which === 'content') return <DocumentContent id={doc.id} identity={identity} />;
    if (which === 'history') return <DocumentHistory doc={doc} names={names} />;
    if (which === 'similar') return <DocumentSimilar id={doc.id} />;
    return <DocumentNotes id={doc.id} draft={note} onDraft={setNote} />;
  };
  const steps = isWaiting(doc) ? null : (
    <StepArrows onStep={detail.step} can={(to) => !busy && neighbors.data?.[to] !== undefined} />
  );
  const more = (
    <DocumentDetailMore
      phone={phone}
      busy={busy}
      file={gone || fileGone ? undefined : { href: download, fileName: doc.file_name }}
      className={
        phone
          ? 'grid size-12 place-items-center rounded-lg outline-none focus-visible:ring-2 focus-visible:ring-ring'
          : TOOL
      }
      panel={panel}
      onEdit={
        phone || editing || doc.unreadable || !editorOf(doc)
          ? undefined
          : () => {
              setEditing(true);
            }
      }
      onUndo={detail.dirty ? detail.undo : undefined}
      onTrash={detail.toTrash}
    />
  );
  const heading = (
    <h1
      title={doc.file_name}
      className={
        phone
          ? 'sr-only'
          : 'mt-1 mb-2 line-clamp-2 font-display text-2xl leading-tight font-semibold wrap-anywhere'
      }
    >
      {title}
    </h1>
  );
  const fields = (
    <>
      <DocumentDuplicates duplicates={doc.duplicates} />
      {lists.settled ? (
        <DetailFields
          doc={doc}
          title={detail.title}
          form={detail.form}
          onChange={detail.change}
          lists={lists.lists}
          customFields={lists.customFields}
          names={names}
          busy={busy || lists.failed}
        />
      ) : (
        <p role="status">{t('documents.detail.loading')}</p>
      )}
    </>
  );
  const actions = (
    <DetailActions doc={doc} gone={gone} detail={detail} lists={lists} neighbors={neighbors} />
  );

  return (
    <section aria-label={title} className="flex h-full min-h-0 flex-col bg-surface">
      {phone && (
        <div inert={full}>
          <DetailPhoneBar list={list} onBack={detail.close} steps={steps} more={more} />
        </div>
      )}
      <PreviewCloseGuardContext.Provider value={{ setUnsaved: detail.setFileDirty, held: false }}>
        <ResizablePanelGroup
          orientation="horizontal"
          disabled={phone}
          className={cn(
            'min-h-0 flex-1',
            PHONE_PAGE,
            // The paper on the whole screen covers the fields too.
            full && 'max-md:[&>[data-panel]:last-of-type]:z-50',
          )}
        >
          <ResizablePanel
            defaultSize="330px"
            minSize="280px"
            maxSize="50%"
            groupResizeBehavior="preserve-pixel-size"
          >
            {phone ? (
              <div
                inert={full}
                className="relative -mt-[18px] min-w-0 rounded-t-[22px] bg-surface px-4 pt-3 pb-4 shadow-[0_-4px_16px_rgb(23_32_38/0.1)]"
              >
                {heading}
                {fields}
              </div>
            ) : (
              <div inert={full} className="flex h-full flex-col">
                <div className="shrink-0 px-6 pt-4">
                  <WayBack list={list} onBack={detail.close}>
                    {steps}
                  </WayBack>
                  {heading}
                </div>
                <Tabs value={tab} onValueChange={setTab} className="min-h-0 flex-1 gap-0">
                  <TabsList className="mx-6 w-auto shrink-0 gap-4 rounded-none border-0 border-b border-border bg-transparent p-0">
                    {TABS.map((name) => (
                      <TabsTrigger
                        key={name}
                        value={name}
                        className="-mb-px flex-none rounded-none border-b-[3px] border-transparent px-0 font-semibold! data-[state=active]:border-current data-[state=active]:bg-transparent data-[state=active]:text-accent-text"
                      >
                        {t(`documents.detail.${name}`)}
                      </TabsTrigger>
                    ))}
                  </TabsList>
                  <div className="min-h-0 flex-1 overflow-y-auto px-6 py-4">
                    <TabsContent value="details">{fields}</TabsContent>
                    <TabsContent value="content">{panel('content')}</TabsContent>
                    <TabsContent value="notes">{panel('notes')}</TabsContent>
                    <TabsContent value="history">{panel('history')}</TabsContent>
                  </div>
                </Tabs>
                {actions}
              </div>
            )}
          </ResizablePanel>
          <ResizableHandle withHandle className="max-md:hidden" />
          <ResizablePanel minSize="320px">
            <DocumentPreview
              doc={doc}
              phone={phone}
              editing={editing}
              full={full}
              onFull={setFull}
              onGone={() => {
                setMissing(doc.source_key);
              }}
              tools={
                <>
                  {!gone && !fileGone && (
                    <SaveFileLink
                      href={download}
                      fileName={doc.file_name}
                      mimeType=""
                      label={t('documents.detail.paper.download')}
                      className={TOOL}
                    />
                  )}
                  <button
                    type="button"
                    aria-label={t('documents.trash.moveToTrash')}
                    title={t('documents.trash.moveToTrash')}
                    disabled={busy}
                    onClick={detail.toTrash}
                    className={TOOL}
                  >
                    <Trash2 aria-hidden="true" className="size-4.5" />
                  </button>
                  {!phone && more}
                </>
              }
            />
          </ResizablePanel>
        </ResizablePanelGroup>
      </PreviewCloseGuardContext.Provider>
      {phone && <div inert={full}>{actions}</div>}
      <ConfirmDialog
        open={detail.question.asking}
        onOpenChange={(open) => {
          if (!open) detail.question.cancel();
        }}
        title={detail.question.title}
        description={detail.question.body}
        cancelLabel={t('documents.detail.stay')}
        confirmLabel={detail.question.yes}
        onConfirm={detail.question.discard}
      />
    </section>
  );
}
