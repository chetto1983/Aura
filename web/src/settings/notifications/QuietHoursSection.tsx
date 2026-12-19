import { useId, useState } from 'react';
import {
  useMutation,
  useQuery,
  useQueryClient,
  type UseMutationResult,
} from '@tanstack/react-query';
import { BellOff } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { fetchQuietHours, setQuietHours, type QuietHoursWindow } from './quietHoursApi';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';

// QuietHoursSection is the person's «Non disturbare»: the hours when Aura keeps a notice aside and
// sends it when they end (internal/cron/quiet_hours.go). The switch is the state, so turning it on
// keeps a night window at once; the two times change it with Save. It draws nothing where there is
// no database to keep it in, and says so when it cannot read it.

const QUIET_HOURS_KEY = ['settings', 'quiet-hours'] as const;
const NIGHT: Required<QuietHoursWindow> = { start: '22:00', end: '07:00' };

type SaveQuietHours = UseMutationResult<QuietHoursWindow, Error, QuietHoursWindow>;

export function QuietHoursSection() {
  const { t } = useTranslation();
  const headingId = useId();
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: QUIET_HOURS_KEY, queryFn: fetchQuietHours, retry: false });
  const save = useMutation({
    mutationFn: setQuietHours,
    onSuccess: (next) => {
      queryClient.setQueryData<QuietHoursWindow | null>(QUIET_HOURS_KEY, next);
    },
  });

  if (status.isError) {
    return (
      <section aria-labelledby={headingId} className="flex max-w-3xl flex-col gap-3">
        <Heading id={headingId} />
        <p role="alert" className="text-[13px] text-danger">
          {t('settings.quietHours.unread')}
        </p>
      </section>
    );
  }
  const stored = status.data;
  if (stored === undefined || stored === null) return null;

  return (
    <section aria-labelledby={headingId} className="flex max-w-3xl flex-col gap-3">
      {/* Keyed by the stored window, so the times start again from what was saved. */}
      <QuietHoursForm
        key={`${stored.start ?? ''}-${stored.end ?? ''}`}
        headingId={headingId}
        stored={stored}
        save={save}
      />
    </section>
  );
}

function Heading({ id }: { readonly id: string }) {
  const { t } = useTranslation();
  return (
    <h2 id={id} className="flex items-center gap-2 text-[20px] font-semibold text-text">
      <BellOff aria-hidden="true" className="size-5 text-accent-text" />
      {t('settings.quietHours.heading')}
    </h2>
  );
}

function QuietHoursForm({
  headingId,
  stored,
  save,
}: {
  readonly headingId: string;
  readonly stored: QuietHoursWindow;
  readonly save: SaveQuietHours;
}) {
  const { t } = useTranslation();
  const pitchId = useId();
  const fromId = useId();
  const toId = useId();
  const sameId = useId();
  const [start, setStart] = useState(stored.start ?? NIGHT.start);
  const [end, setEnd] = useState(stored.end ?? NIGHT.end);
  const on = stored.start !== undefined;
  const checked = save.isPending ? save.variables.start !== undefined : on;
  const same = start === end;
  const changed = start !== stored.start || end !== stored.end;

  return (
    <>
      <div className="flex min-h-11 items-center justify-between gap-3">
        <Heading id={headingId} />
        <span className="flex shrink-0 items-center gap-2">
          {save.isPending ? <Spinner /> : null}
          <Switch
            aria-labelledby={headingId}
            aria-describedby={pitchId}
            checked={checked}
            disabled={save.isPending}
            onCheckedChange={(next) => {
              save.mutate(next ? { start, end } : {});
            }}
            className="data-[state=checked]:bg-info"
          />
        </span>
      </div>
      <p id={pitchId} className="text-[15px] leading-relaxed text-text-muted">
        {t('settings.quietHours.pitch')}
      </p>
      {on ? (
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(event) => {
            event.preventDefault();
            save.mutate({ start, end });
          }}
        >
          <TimeField
            id={fromId}
            label={t('settings.quietHours.from')}
            value={start}
            same={same}
            sameId={sameId}
            onChange={setStart}
          />
          <TimeField
            id={toId}
            label={t('settings.quietHours.to')}
            value={end}
            same={same}
            sameId={sameId}
            onChange={setEnd}
          />
          <Button
            type="submit"
            disabled={save.isPending || same || !changed}
            aria-busy={save.isPending || undefined}
          >
            {t('settings.quietHours.save')}
          </Button>
        </form>
      ) : null}
      {on && same ? (
        <p id={sameId} className="text-[13px] text-danger">
          {t('settings.quietHours.same')}
        </p>
      ) : null}
      {save.isError ? (
        <p role="alert" className="text-[13px] text-danger">
          {t('settings.quietHours.error')}
        </p>
      ) : null}
    </>
  );
}

function TimeField({
  id,
  label,
  value,
  same,
  sameId,
  onChange,
}: {
  readonly id: string;
  readonly label: string;
  readonly value: string;
  readonly same: boolean;
  readonly sameId: string;
  readonly onChange: (next: string) => void;
}) {
  return (
    <div className="flex flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="time"
        required
        value={value}
        className="w-36 text-[15px] tabular-nums"
        aria-invalid={same || undefined}
        aria-describedby={same ? sameId : undefined}
        onChange={(event) => {
          onChange(event.target.value);
        }}
      />
    </div>
  );
}
