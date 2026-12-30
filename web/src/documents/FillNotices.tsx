import { useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router';
import { useTranslation } from 'react-i18next';
import { X } from 'lucide-react';
import { dismissCompanyLine, fetchFill, fillBefore, type FillState } from './workspaceApi';
import { useWrite } from './useWrite';
import { Button } from '@/components/ui/button';
import { useCapabilities } from '@/admin/useAdmin';

const LINE = 'flex flex-wrap items-center gap-2 border-b border-border px-4 py-2 text-sm';
const TAP = 'min-h-[44px] md:min-h-8';

/** FillNotices are the two lines over the documents: the papers from before that are still empty, and
 * a company missing from the profile while papers wait. */
export function FillNotices() {
  const { t } = useTranslation();
  const { identityId } = useCapabilities();
  const client = useQueryClient();
  const write = useWrite('documents.detail.failed');
  // Under the documents' key: what changes a document asks the lines again.
  const key = ['documents', identityId, 'fill'];
  const { data } = useQuery({
    queryKey: key,
    queryFn: ({ signal }) => fetchFill(signal),
    enabled: !!identityId,
    refetchOnMount: 'always',
    // While a line stands, the profile or another device may answer it.
    refetchInterval: ({ state }) =>
      state.data && (state.data.before > 0 || state.data.needs_company) ? 10_000 : false,
    retry: false,
  });
  if (!data) return null;
  const answer = (send: () => Promise<void>, gone: Partial<FillState>) => {
    write.run(async () => {
      await send();
      await client.cancelQueries({ queryKey: key });
      client.setQueryData<FillState>(key, (held) => held && { ...held, ...gone });
    });
  };
  return (
    <>
      {data.before > 0 && (
        <div className={LINE}>
          <p className="min-w-0 flex-1 basis-48">
            {t('documents.fill.before', { count: data.before })}
          </p>
          <Button
            size="sm"
            variant="outline"
            className={TAP}
            disabled={write.busy}
            onClick={() => {
              answer(fillBefore, { before: 0 });
            }}
          >
            {t('documents.fill.fillThem')}
          </Button>
        </div>
      )}
      {data.needs_company && (
        <div className={LINE}>
          <p className="min-w-0 flex-1 basis-48">{t('documents.fill.company')}</p>
          <Button asChild size="sm" variant="outline" className={TAP}>
            <Link to="/?settings=profile">{t('documents.fill.openProfile')}</Link>
          </Button>
          <Button
            size="icon"
            variant="ghost"
            className="min-h-[44px] min-w-[44px] md:min-h-8 md:min-w-8"
            aria-label={t('documents.fill.dismiss')}
            disabled={write.busy}
            onClick={() => {
              answer(dismissCompanyLine, { needs_company: false });
            }}
          >
            <X aria-hidden />
          </Button>
        </div>
      )}
      {write.error && (
        <p role="alert" className="px-4 py-2 text-sm text-danger">
          {write.error}
        </p>
      )}
    </>
  );
}
