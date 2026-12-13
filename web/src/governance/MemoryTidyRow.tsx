import { useId } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { TriangleAlert } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchMemoryTidy, setMemoryTidy, type MemoryTidyStatus } from './memoryTidyApi';
import { runWords } from './scheduleWords';
import { Spinner } from '@/components/Spinner';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';

// MemoryTidyRow is the weekly memory tidy under the Scheduler's list: a switch, not a job, because
// the tidy is Aura's own and the person only decides whether it runs. It draws nothing until its
// state is known, and nothing where there is no memory to tidy. A state it could not read is said,
// so the switch does not vanish without a word.

const MEMORY_TIDY_KEY = ['governance', 'memory-tidy'] as const;

export function MemoryTidyRow() {
  const { t } = useTranslation();
  const switchId = useId();
  const stateId = useId();
  const queryClient = useQueryClient();
  const status = useQuery({
    queryKey: MEMORY_TIDY_KEY,
    queryFn: fetchMemoryTidy,
    retry: false,
    refetchOnWindowFocus: true,
  });
  const toggle = useMutation({
    mutationFn: setMemoryTidy,
    onSuccess: (next) => {
      queryClient.setQueryData<MemoryTidyStatus | null>(MEMORY_TIDY_KEY, next);
    },
  });

  if (status.isError) {
    return (
      <section className="flex flex-col border-t border-border px-3 pt-1 pb-3">
        <p className="flex min-h-11 items-center text-[15px] font-semibold text-text">
          {t('governance.scheduler.memoryTidy.label')}
        </p>
        <p role="alert" className="text-[13px] text-danger">
          {t('governance.scheduler.memoryTidy.unread')}
        </p>
      </section>
    );
  }
  const tidy = status.data;
  if (tidy === undefined || tidy === null) return null;

  return (
    <section className="flex flex-col border-t border-border px-3 pt-1 pb-3">
      <Label htmlFor={switchId} className="min-h-11 cursor-pointer justify-between gap-3">
        <span className="min-w-0 text-[15px] font-semibold text-text">
          {t('governance.scheduler.memoryTidy.label')}
        </span>
        <span className="flex shrink-0 items-center gap-2">
          {toggle.isPending ? <Spinner /> : null}
          <Switch
            id={switchId}
            checked={toggle.isPending ? toggle.variables : tidy.enabled}
            disabled={toggle.isPending}
            aria-describedby={stateId}
            onCheckedChange={(next) => {
              toggle.mutate(next);
            }}
            className="data-[state=checked]:bg-info"
          />
        </span>
      </Label>
      <div id={stateId} className="flex flex-col gap-1 text-[13px] text-text-muted">
        <TidyState tidy={tidy} />
      </div>
      {toggle.isError ? (
        <p role="alert" className="mt-1 text-[13px] text-danger">
          {t('governance.scheduler.memoryTidy.error')}
        </p>
      ) : null}
    </section>
  );
}

function TidyState({ tidy }: { readonly tidy: MemoryTidyStatus }) {
  const { t, i18n } = useTranslation();
  const when = runWords(tidy.next_run_at ?? '', tidy.tz ?? '', i18n.language);
  const failed = t('governance.scheduler.memoryTidy.failed');
  return (
    <>
      {tidy.enabled ? (
        <p className="tabular-nums">{t('governance.scheduler.memoryTidy.on', { when })}</p>
      ) : (
        <p>{t('governance.scheduler.memoryTidy.pitch')}</p>
      )}
      {tidy.last_run_failed ? (
        <p className="flex items-start gap-1.5 text-warning">
          <TriangleAlert aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
          {/* Switched off after a failed run, it has no next one to promise. */}
          <span>
            {tidy.enabled ? `${failed} ${t('governance.scheduler.memoryTidy.retries')}` : failed}
          </span>
        </p>
      ) : null}
    </>
  );
}
