import { useId, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Field, ScheduleFields } from './ScheduleFields';
import { formIsComplete, nextRunOf, readSchedule, writeSchedule } from './scheduleForm';
import { kindLabel, runWords } from './scheduleWords';
import { editedPayload, payloadIsEditable, payloadText, payloadTitle } from './schedulerPayload';
import { useEditTask } from './useSchedulerMutations';
import { zoneIsValid } from './zonedTime';
import type { SchedulerTask } from './governanceApi';
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Select } from '@/components/ui/select';
import { Textarea } from '@/components/ui/textarea';

// SchedulerEditDialog renames, rewords and reschedules a task (GOV-03 edit). It opens on what is
// stored and sends back only what it owns: an unusual cron and the payload's other keys survive
// the edit. The server's cron engine stays the judge of the grammar, and its 400 surfaces as the
// inline error.

const TITLE_MAX = 80;

export interface SchedulerEditDialogProps {
  readonly task: SchedulerTask;
  readonly open: boolean;
  readonly onClose: () => void;
}

export function SchedulerEditDialog({ task, open, onClose }: SchedulerEditDialogProps) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const edit = useEditTask();

  const [title, setTitle] = useState(payloadTitle(task.Payload));
  const [text, setText] = useState(payloadText(task.Kind, task.Payload));
  const [form, setForm] = useState(() => readSchedule(task));
  const [tz, setTz] = useState(task.TZ);
  const [notify, setNotify] = useState(task.NotifyRoute);
  const [openedAt] = useState(() => new Date());

  const next = nextRunOf(form, task, tz, openedAt);
  const complete = formIsComplete(form, tz);
  const canSave = form.preset === 'custom' ? complete : next !== null;

  function close() {
    edit.reset();
    onClose();
  }

  function submit() {
    const payload = editedPayload(task.Kind, task.Payload, title, text);
    edit.mutate(
      {
        id: task.ID,
        req: {
          ...writeSchedule(form, task, tz),
          tz,
          notify,
          ...(payload === undefined ? {} : { payload }),
        },
      },
      { onSuccess: close },
    );
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(nextOpen) => {
        if (!nextOpen) close();
      }}
    >
      <DialogContent className="max-h-[90dvh] max-w-md overflow-y-auto">
        <DialogHeader>
          <DialogTitle>{t('governance.scheduler.edit.title')}</DialogTitle>
          <DialogDescription>{kindLabel(task.Kind, t)}</DialogDescription>
        </DialogHeader>

        <div className="flex flex-col gap-3">
          {payloadIsEditable(task.Kind) && (
            <>
              <Field id={`${id}-name`} label={t('governance.scheduler.edit.name')}>
                <Input
                  id={`${id}-name`}
                  value={title}
                  maxLength={TITLE_MAX}
                  placeholder={t('governance.scheduler.edit.nameHint')}
                  onChange={(e) => {
                    setTitle(e.currentTarget.value);
                  }}
                />
              </Field>
              <Field id={`${id}-what`} label={t('governance.scheduler.edit.what')}>
                <Textarea
                  id={`${id}-what`}
                  rows={4}
                  value={text}
                  placeholder={t('governance.scheduler.edit.whatHint')}
                  onChange={(e) => {
                    setText(e.currentTarget.value);
                  }}
                />
              </Field>
            </>
          )}

          <ScheduleFields form={form} onChange={setForm} />
          {form.preset === 'once' && complete && next === null && (
            <p role="alert" className="text-[13px] text-danger">
              {t('governance.scheduler.edit.past')}
            </p>
          )}
          {next !== null && task.Status !== 'paused' && (
            <p className="text-[13px] tabular-nums text-text-muted">
              {t('governance.scheduler.edit.next', { when: runWords(next, tz, i18n.language) })}
            </p>
          )}

          <Field id={`${id}-notify`} label={t('governance.scheduler.edit.notify')}>
            <Select
              id={`${id}-notify`}
              value={notify}
              onValueChange={setNotify}
              options={[
                { value: 'stdout', label: t('governance.scheduler.edit.route.stdout') },
                { value: 'telegram', label: 'Telegram' },
                { value: 'whatsapp', label: 'WhatsApp' },
                { value: 'email', label: 'Email' },
                { value: 'none', label: t('governance.scheduler.edit.route.none') },
              ]}
            />
          </Field>

          <details className="rounded-md border border-border px-3 py-2">
            <summary className="cursor-pointer text-[13px] font-semibold text-text-muted">
              {t('governance.scheduler.edit.advanced')}
            </summary>
            <div className="mt-3">
              <Field id={`${id}-tz`} label={t('governance.scheduler.edit.tz')}>
                <Input
                  id={`${id}-tz`}
                  value={tz}
                  placeholder="Europe/Rome"
                  aria-invalid={zoneIsValid(tz) ? undefined : true}
                  onChange={(e) => {
                    setTz(e.currentTarget.value);
                  }}
                />
              </Field>
            </div>
          </details>

          {edit.isError && (
            <Alert variant="destructive">
              <AlertDescription>{t('governance.scheduler.edit.error')}</AlertDescription>
            </Alert>
          )}
        </div>

        <DialogFooter>
          <Button type="button" variant="outline" onClick={close}>
            {t('governance.scheduler.edit.cancel')}
          </Button>
          <Button type="button" onClick={submit} disabled={edit.isPending || !canSave}>
            {edit.isPending
              ? t('governance.scheduler.edit.saving')
              : t('governance.scheduler.edit.save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
