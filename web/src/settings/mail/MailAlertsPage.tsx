import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { NoticeButton, SettingsNotice } from '../SettingsNotice';
import { ActionRow, LinkRow, SettingsCard, SwitchRow } from '../SettingsRows';
import { settingsRowId } from '../settingsSections';
import { afterSave, isEdited, shownText, typedInto, type Draft } from '../draft';
import { useUnsavedGuard } from '../../shell/area/useUnsavedGuard';
import { SENTENCE_MAX } from './mailAlertApi';
import { useMailAlert } from './useMailAlert';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';

// The alerts on important mail: their switch on Notifications, which is also the consent to have a
// model read each new mail's sender, subject and first 600 characters, and the page it opens,
// "Avvisami per…" in the person's own words with the two arms, memory and documents, each off until
// chosen. One save at a time: every control waits while one is in flight. They draw nothing where
// there is no database, and offer a retry when they cannot read.

/** The rows of Notifications. Both are there before the read answers and whatever it says, so that
 * nothing under them moves while a finger is on its way. */
export function ImportantMailRows({ onOpen }: { readonly onOpen: () => void }) {
  const { t } = useTranslation();
  const { status, save } = useMailAlert();
  if (status.isError) return <Unread onRetry={() => void status.refetch()} />;
  if (status.data === null) return null;
  const enabled = status.data?.enabled ?? false;
  return (
    <>
      <SwitchRow
        label={t('settings.notifications.mail')}
        hint={t('settings.mail.alert.consent')}
        checked={enabled}
        busy={save.isPending}
        disabled={status.data === undefined}
        error={save.isError ? t('settings.mail.alert.error') : undefined}
        onChange={(next) => {
          save.mutate({ enabled: next });
        }}
      />
      <LinkRow
        id={settingsRowId('mail-alerts')}
        label={t('settings.pages.mail-alerts')}
        disabled={!enabled}
        onOpen={onOpen}
      />
    </>
  );
}

/** Which mail matters. It can be written while the alerts are off, and says that they are. */
export function MailAlertsPage({
  onOpenNotifications,
}: {
  readonly onOpenNotifications: () => void;
}) {
  const { t } = useTranslation();
  const { status, save } = useMailAlert();
  const stored = status.data;
  // Once read, the page stays: a later read that fails must not take the words being typed.
  if (stored === undefined && status.isError) {
    return (
      <SettingsCard>
        <Unread onRetry={() => void status.refetch()} />
      </SettingsCard>
    );
  }
  if (stored === undefined || stored === null) return null;
  return (
    <>
      {stored.enabled ? (
        <p className="px-3 text-[0.9rem] text-text-faint">{t('settings.mail.alert.pitch')}</p>
      ) : (
        <SettingsNotice sentence={t('settings.mail.alert.off')}>
          <NoticeButton onPress={onOpenNotifications}>
            {t('settings.pages.notifications')}
          </NoticeButton>
        </SettingsNotice>
      )}
      <SettingsCard>
        <SentenceField
          stored={stored.sentence}
          pending={save.isPending}
          // The two switches below write through the same mutation.
          sent={save.isPending ? save.variables.sentence : undefined}
          failed={save.isError && save.variables.sentence !== undefined}
          onSave={(sentence, kept) => {
            save.mutate(
              { sentence },
              {
                onSuccess: (next) => {
                  kept(next.sentence);
                },
              },
            );
          }}
        />
      </SettingsCard>
      <SettingsCard>
        <SwitchRow
          label={t('settings.mail.alert.memoryLabel')}
          hint={t('settings.mail.alert.memoryPitch')}
          checked={stored.memory}
          busy={save.isPending && save.variables.memory !== undefined}
          disabled={save.isPending}
          onChange={(memory) => {
            save.mutate({ memory });
          }}
        />
        <SwitchRow
          label={t('settings.mail.alert.documentsLabel')}
          hint={t('settings.mail.alert.documentsPitch')}
          checked={stored.documents}
          busy={save.isPending && save.variables.documents !== undefined}
          disabled={save.isPending}
          onChange={(documents) => {
            save.mutate({ documents });
          }}
        />
      </SettingsCard>
      {save.isError && save.variables.sentence === undefined ? (
        <p role="alert" className="px-3 text-[0.9rem] text-danger">
          {t('settings.mail.alert.error')}
        </p>
      ) : null}
    </>
  );
}

function Unread({ onRetry }: { readonly onRetry: () => void }) {
  const { t } = useTranslation();
  return (
    <div role="alert">
      <ActionRow label={t('settings.mail.alert.unread')}>
        <Button variant="outline" onClick={onRetry}>
          {t('settings.mail.alert.retry')}
        </Button>
      </ActionRow>
    </div>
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
  sent,
  failed,
  onSave,
}: {
  readonly stored: string;
  readonly pending: boolean;
  /** The words on their way to who keeps them. */
  readonly sent: string | undefined;
  readonly failed: boolean;
  readonly onSave: (sentence: string, kept: (sentence: string) => void) => void;
}) {
  const { t } = useTranslation();
  const fieldId = useId();
  const hintId = useId();
  // Only what was typed is kept here: an untouched field follows the server.
  const [typed, setTyped] = useState<Draft>();
  const draft = shownText(typed, stored, oneLine);
  const dirty = isEdited(typed, stored, oneLine);
  const guard = useUnsavedGuard(dirty, {
    isPending: sent !== undefined,
    isError: failed,
    unsent: sent !== undefined && draft !== sent,
  });
  const count = Array.from(draft).length;

  return (
    <form
      className="flex flex-col gap-2 px-4 py-3"
      onSubmit={(event) => {
        event.preventDefault();
        onSave(draft, (kept) => {
          // What was typed while the save was on its way is still the person's, and unsaved.
          setTyped((current) => afterSave(current, draft, kept, oneLine));
        });
      }}
    >
      <Label htmlFor={fieldId} className="text-[0.9rem] font-medium">
        {t('settings.mail.alert.sentenceLabel')}
      </Label>
      <Textarea
        id={fieldId}
        aria-describedby={hintId}
        value={draft}
        placeholder={t('settings.mail.alert.sentencePlaceholder')}
        className="min-h-28 text-[1.0325rem]"
        onChange={(event) => {
          const next = Array.from(event.target.value).slice(0, SENTENCE_MAX).join('');
          setTyped((current) => typedInto(current, next, stored, oneLine));
        }}
      />
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p id={hintId} className="min-w-0 flex-[1_1_12rem] text-[0.9rem] text-text-faint">
          {t('settings.mail.alert.sentenceHint')}{' '}
          <span className="tabular-nums">
            {t('settings.mail.alert.sentenceCount', { count, max: SENTENCE_MAX })}
          </span>
        </p>
        <Button type="submit" disabled={pending || !dirty} aria-busy={pending || undefined}>
          {t('settings.mail.alert.save')}
        </Button>
      </div>
      {failed && dirty ? (
        <p role="alert" className="text-[0.9rem] text-danger">
          {t('settings.mail.alert.error')}
        </p>
      ) : null}
      {guard}
    </form>
  );
}
