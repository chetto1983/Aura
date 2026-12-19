import { useId, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { BellRing } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import {
  fetchMailAlert,
  SENTENCE_MAX,
  setMailAlert,
  type MailAlertChange,
  type MailAlertStatus,
} from './mailAlertApi';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';

// MailAlertSection is the person's «Avvisami delle mail importanti» (internal/mailalert): the
// switch, which is also the consent to send each new mail's sender, subject and first 600
// characters to the decision route, "Avvisami per…" in the person's own words, and the two arms,
// memory and documents, each off until chosen. One save at a time: every control waits while one is
// in flight, and what a switch shows is what the server last kept, so a save that fails leaves it
// where it was. It draws nothing where there is no database, and offers a retry when it cannot read.

const MAIL_ALERT_KEY = ['settings', 'mail-alert'] as const;

export function MailAlertSection() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: MAIL_ALERT_KEY, queryFn: fetchMailAlert, retry: false });
  const save = useMutation({
    mutationFn: setMailAlert,
    onSuccess: (next) => {
      queryClient.setQueryData<MailAlertStatus | null>(MAIL_ALERT_KEY, next);
    },
  });

  if (status.isError) {
    return (
      <section className="flex max-w-3xl flex-col items-start gap-3">
        <p role="alert" className="text-[13px] text-danger">
          {t('settings.mail.alert.unread')}
        </p>
        <Button
          variant="outline"
          onClick={() => {
            void status.refetch();
          }}
        >
          {t('settings.mail.alert.retry')}
        </Button>
      </section>
    );
  }
  const stored = status.data;
  if (stored === undefined || stored === null) return null;

  return (
    <MailAlertForm
      stored={stored}
      pending={save.isPending}
      failed={save.isError}
      onSave={(change) => {
        save.mutate(change);
      }}
    />
  );
}

function MailAlertForm({
  stored,
  pending,
  failed,
  onSave,
}: {
  readonly stored: MailAlertStatus;
  readonly pending: boolean;
  readonly failed: boolean;
  readonly onSave: (change: MailAlertChange) => void;
}) {
  const { t } = useTranslation();
  const headingId = useId();
  const consentId = useId();

  return (
    <section aria-labelledby={headingId} className="flex max-w-3xl flex-col gap-3">
      <div className="flex min-h-11 items-center justify-between gap-3">
        <h3 id={headingId} className="flex items-center gap-2 text-[17px] font-semibold text-text">
          <BellRing aria-hidden="true" className="size-5 text-accent-text" />
          {t('settings.mail.alert.heading')}
        </h3>
        <span className="flex shrink-0 items-center gap-2">
          {pending ? <Spinner /> : null}
          <Switch
            aria-labelledby={headingId}
            aria-describedby={consentId}
            checked={stored.enabled}
            disabled={pending}
            onCheckedChange={(enabled) => {
              onSave({ enabled });
            }}
            className="data-[state=checked]:bg-info"
          />
        </span>
      </div>
      <p className="text-[15px] leading-relaxed text-text-muted">
        {t('settings.mail.alert.pitch')}
      </p>
      <p id={consentId} className="text-[15px] leading-relaxed text-text-muted">
        {t('settings.mail.alert.consent')}
      </p>
      {/* Keyed by the kept sentence, so the draft starts again from what was saved. */}
      <SentenceField
        key={stored.sentence}
        stored={stored.sentence}
        pending={pending}
        onSave={onSave}
      />
      <ArmSwitch
        label={t('settings.mail.alert.memoryLabel')}
        pitch={t('settings.mail.alert.memoryPitch')}
        checked={stored.memory}
        disabled={pending}
        onChange={(memory) => {
          onSave({ memory });
        }}
      />
      <ArmSwitch
        label={t('settings.mail.alert.documentsLabel')}
        pitch={t('settings.mail.alert.documentsPitch')}
        checked={stored.documents}
        disabled={pending}
        onChange={(documents) => {
          onSave({ documents });
        }}
      />
      {failed ? (
        <p role="alert" className="text-[13px] text-danger">
          {t('settings.mail.alert.error')}
        </p>
      ) : null}
    </section>
  );
}

// GO_SPACE is Go's unicode.IsSpace, which the server splits on: JavaScript's \s leaves out U+0085
// and takes in U+FEFF, which Go keeps inside a word.
const GO_SPACE = /[\t\n\v\f\r \u0085\u00a0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]+/u;

// oneLine is the sentence as the server keeps it (mailalert.CleanSentence): a control character that
// is not a space dropped, its words on one line, one space apart, so a draft differing from the kept
// one only there is not a change.
function oneLine(text: string): string {
  return text
    .replace(/\p{Cc}/gu, (c) => (GO_SPACE.test(c) ? c : ''))
    .split(GO_SPACE)
    .filter(Boolean)
    .join(' ');
}

function SentenceField({
  stored,
  pending,
  onSave,
}: {
  readonly stored: string;
  readonly pending: boolean;
  readonly onSave: (change: MailAlertChange) => void;
}) {
  const { t } = useTranslation();
  const fieldId = useId();
  const hintId = useId();
  const [draft, setDraft] = useState(stored);
  const count = Array.from(draft).length;

  return (
    <form
      className="flex flex-col gap-1.5"
      onSubmit={(event) => {
        event.preventDefault();
        onSave({ sentence: draft });
      }}
    >
      <Label htmlFor={fieldId}>{t('settings.mail.alert.sentenceLabel')}</Label>
      <Textarea
        id={fieldId}
        aria-describedby={hintId}
        value={draft}
        placeholder={t('settings.mail.alert.sentencePlaceholder')}
        className="min-h-20 text-[15px]"
        onChange={(event) => {
          setDraft(Array.from(event.target.value).slice(0, SENTENCE_MAX).join(''));
        }}
      />
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p id={hintId} className="text-[13px] text-text-muted">
          {t('settings.mail.alert.sentenceHint')}{' '}
          <span className="tabular-nums">
            {t('settings.mail.alert.sentenceCount', { count, max: SENTENCE_MAX })}
          </span>
        </p>
        <Button
          type="submit"
          disabled={pending || oneLine(draft) === stored}
          aria-busy={pending || undefined}
        >
          {t('settings.mail.alert.save')}
        </Button>
      </div>
    </form>
  );
}

function ArmSwitch({
  label,
  pitch,
  checked,
  disabled,
  onChange,
}: {
  readonly label: string;
  readonly pitch: string;
  readonly checked: boolean;
  readonly disabled: boolean;
  readonly onChange: (next: boolean) => void;
}) {
  const labelId = useId();
  const pitchId = useId();
  return (
    <div className="flex items-start justify-between gap-3">
      <div className="flex flex-col gap-0.5">
        <span id={labelId} className="text-[15px] font-medium text-text">
          {label}
        </span>
        <span id={pitchId} className="text-[13px] text-text-muted">
          {pitch}
        </span>
      </div>
      <Switch
        aria-labelledby={labelId}
        aria-describedby={pitchId}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
        className="mt-1 data-[state=checked]:bg-info"
      />
    </div>
  );
}
