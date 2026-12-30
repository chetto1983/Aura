import type { ReactNode } from 'react';
import { Check } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import type { DocumentListsState } from './useDocumentLists';
import { isWaiting, type DetailState } from './useDocumentDetail';
import type { usePlace } from './useListPlace';
import type { DocumentDetail } from './documentsApi';
import { Button } from '@/components/ui/button';
import { ariaKeys } from '@/lib/shortcuts';

function Notice({ children }: { readonly children: ReactNode }) {
  return (
    <p role="alert" className="py-1 text-sm">
      {children}
    </p>
  );
}

/**
 * What stands at the bottom of an open document, always in sight: what went wrong, "Salva" once
 * something changed, and for a paper that waits "Va bene, avanti" and "Salta".
 */
export function DetailActions({
  doc,
  gone,
  detail,
  lists,
  neighbors,
}: {
  readonly doc: DocumentDetail;
  readonly gone: boolean;
  readonly detail: DetailState;
  readonly lists: DocumentListsState;
  readonly neighbors: ReturnType<typeof usePlace>;
}) {
  const { t } = useTranslation();
  const { busy, dirty, error } = detail;
  const waits = isWaiting(doc);
  const lost = neighbors.isPending || neighbors.isError;
  if (!waits && !dirty && !error && !gone && !neighbors.isError && !lists.failed) return null;
  return (
    <footer className="flex shrink-0 flex-col gap-2 bg-surface px-4 pt-2 pb-[max(0.75rem,env(safe-area-inset-bottom))] md:px-6 md:pb-4">
      {error && (
        <p role="alert" className="py-1 text-sm text-danger">
          {error}
        </p>
      )}
      {gone && !detail.titleUnsure && <Notice>{t('documents.detail.gone')}</Notice>}
      {neighbors.isError && !gone && (
        <Notice>
          {t('documents.detail.navigationFailed')}{' '}
          <Button
            variant="outline"
            onClick={() => {
              void neighbors.refetch();
            }}
          >
            {t('documents.workspace.retry')}
          </Button>
        </Notice>
      )}
      {lists.failed && (
        <Notice>
          {t('documents.detail.listsFailed')}{' '}
          <Button variant="outline" onClick={lists.retry}>
            {t('documents.detail.retryLists')}
          </Button>
        </Notice>
      )}
      {dirty && (
        <Button
          variant="outline"
          disabled={!detail.canSave}
          aria-keyshortcuts={ariaKeys('documents.detail', 'save')}
          onClick={detail.save}
          className="w-full rounded-full font-semibold!"
        >
          {t('documents.detail.save')}
        </Button>
      )}
      {waits && (
        <div className="flex gap-2.5">
          <Button
            disabled={busy || lost || gone || lists.failed || !lists.settled}
            onClick={detail.confirm}
            className="h-[50px] min-w-0 flex-1 rounded-full font-semibold!"
          >
            <Check aria-hidden="true" className="size-5" />
            {t('documents.detail.reviewNext')}
          </Button>
          <Button
            variant="outline"
            disabled={busy || lost}
            onClick={detail.skip}
            className="h-[50px] rounded-full border-border bg-surface font-semibold!"
          >
            {t('documents.detail.skip')}
          </Button>
        </div>
      )}
    </footer>
  );
}
