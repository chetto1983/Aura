import { useId, type ComponentProps, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { PRESETS, type Preset, type ScheduleForm } from './scheduleForm';
import { weekdayName } from './scheduleWords';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select } from '@/components/ui/select';

// ScheduleFields is the edit dialog's "When": the cadence by name, then only the fields that
// cadence needs. A cron expression shows only for a custom one.

const MONDAY_FIRST = [1, 2, 3, 4, 5, 6, 0] as const;

export function Field({
  id,
  label,
  children,
}: {
  readonly id: string;
  readonly label: string;
  readonly children: ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-1 flex-col gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children}
    </div>
  );
}

export interface ScheduleFieldsProps {
  readonly form: ScheduleForm;
  readonly onChange: (form: ScheduleForm) => void;
}

export function ScheduleFields({ form, onChange }: ScheduleFieldsProps) {
  const { t, i18n } = useTranslation();
  const id = useId();
  const { preset } = form;

  function input(key: 'time' | 'at' | 'everyMinutes' | 'cron', props: ComponentProps<'input'>) {
    return (
      <Field id={`${id}-${key}`} label={t(`governance.scheduler.edit.${key}`)}>
        <Input
          id={`${id}-${key}`}
          value={form[key]}
          onChange={(e) => {
            onChange({ ...form, [key]: e.currentTarget.value });
          }}
          {...props}
        />
      </Field>
    );
  }

  return (
    <>
      <Field id={`${id}-when`} label={t('governance.scheduler.edit.when')}>
        <Select
          id={`${id}-when`}
          value={preset}
          onValueChange={(next) => {
            onChange({ ...form, preset: next as Preset });
          }}
          options={PRESETS.map((value) => ({
            value,
            label: t(`governance.scheduler.edit.preset.${value}`),
          }))}
        />
      </Field>
      <div className="flex gap-3">
        {preset === 'weekly' && (
          <Field id={`${id}-day`} label={t('governance.scheduler.edit.day')}>
            <Select
              id={`${id}-day`}
              value={String(form.weekday)}
              onValueChange={(next) => {
                onChange({ ...form, weekday: Number(next) });
              }}
              options={MONDAY_FIRST.map((day) => ({
                value: String(day),
                label: weekdayName(day, i18n.language),
              }))}
            />
          </Field>
        )}
        {(preset === 'daily' || preset === 'weekdays' || preset === 'weekly') &&
          input('time', { type: 'time' })}
        {preset === 'once' && input('at', { type: 'datetime-local' })}
        {preset === 'interval' && input('everyMinutes', { type: 'number', min: 5 })}
        {preset === 'custom' &&
          input('cron', {
            className: 'font-mono',
            placeholder: t('governance.scheduler.edit.cronHint'),
          })}
      </div>
    </>
  );
}
