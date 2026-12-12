import { useContext, useEffect, useState } from 'react';
import type { CardListSlotProps } from '@svar-ui/react-kanban';
import { useTranslation } from 'react-i18next';
import { PipelinePaging, type StagePaging } from './useStageDeals';
import { Button } from '@/components/ui/button';

/** A stage whose page failed, with its retry. The stack layout leaves out a stage without cards,
 * so there the pipeline shows this above the board, with the stage's name. */
export function CRMStageFailed(props: { readonly name?: string; readonly onRetry: () => void }) {
  const { name, onRetry } = props;
  const { t } = useTranslation();
  return (
    <div role="alert" className="flex flex-col items-start gap-1 px-2 py-2 text-xs text-danger">
      {name !== undefined && <span className="font-semibold">{name}</span>}
      {t('crm.pipeline.pageFailed')}
      <Button type="button" size="sm" variant="ghost" onClick={onRetry}>
        {t('crm.pipeline.retry')}
      </Button>
    </div>
  );
}

/** The end of a stage's column (SVAR's cardListEnd slot): it asks for the stage's next page as
 * it comes into reach, as LibreChat's ScrollSentinel does, and after a failed page it offers a
 * retry instead. The observer watches the viewport, which every clipping scroll ancestor (the
 * column, the board) still limits, and is rebuilt once each page settles: an end still in reach
 * after a short page asks again. */
export function CRMPipelineEnd({ column }: CardListSlotProps) {
  const { t } = useTranslation();
  const { loadMore, retry } = useContext(PipelinePaging);
  const stage = String(column.id);
  const { hasMore = false, loading = false, failed = false } = column as Partial<StagePaging>;
  const [node, setNode] = useState<HTMLDivElement | null>(null);
  const active = hasMore && !loading && !failed;

  useEffect(() => {
    if (node === null || !active || typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry?.isIntersecting === true) loadMore(stage);
      },
      { rootMargin: '0px 0px 400px 0px' },
    );
    observer.observe(node);
    return () => {
      observer.disconnect();
    };
  }, [node, active, stage, loadMore]);

  if (failed)
    return (
      <CRMStageFailed
        onRetry={() => {
          retry(stage);
        }}
      />
    );
  if (!hasMore) return null;
  return (
    <div ref={setNode} data-stage-end={stage} className="flex min-h-10 justify-center py-2">
      {loading && (
        <span role="status" className="text-xs text-text-muted">
          {t('crm.loading')}
        </span>
      )}
    </div>
  );
}
