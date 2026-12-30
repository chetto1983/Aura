import { useId } from 'react';
import { Pencil } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Field } from './DetailField';
import type { TitleRefusal } from './documentsApi';
import { Input } from '@/components/ui/input';
import { cn } from '@/lib/utils';

/** The document's title, which is its file's name without the ending. */
export function TitleField({
  value,
  refused,
  busy,
  className,
  onChange,
  onEnter,
}: {
  readonly value: string;
  /** Why the last one was refused, until another is typed. */
  readonly refused: TitleRefusal | undefined;
  readonly busy: boolean;
  readonly className: string;
  readonly onChange: (title: string) => void;
  /** Enter saves, as "Salva" does. */
  readonly onEnter: () => void;
}) {
  const { t } = useTranslation();
  const reasonId = useId();
  return (
    <div className="min-w-0">
      <Field legend={t('documents.detail.title')}>
        <span className="relative block min-w-0">
          <Input
            aria-label={t('documents.detail.title')}
            value={value}
            disabled={busy}
            autoComplete="off"
            className={cn(className, 'block pr-7 text-ellipsis md:pr-10')}
            {...(refused === undefined
              ? {}
              : { 'aria-invalid': true, 'aria-describedby': reasonId })}
            onChange={(event) => {
              onChange(event.target.value);
            }}
            onKeyDown={(event) => {
              if (event.key !== 'Enter' || event.nativeEvent.isComposing) return;
              event.preventDefault();
              onEnter();
            }}
          />
          <Pencil
            aria-hidden="true"
            className="pointer-events-none absolute top-1/2 right-0.5 size-4 -translate-y-1/2 text-text-muted md:right-3.5"
          />
        </span>
      </Field>
      {refused !== undefined && (
        <p id={reasonId} role="alert" className="py-2 text-sm text-danger md:pt-1.5 md:pb-0">
          {t(`documents.detail.titleRefused.${refused}`)}
        </p>
      )}
    </div>
  );
}
