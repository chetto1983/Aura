import type { ComponentProps } from 'react';
import { Trash2 } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import { storedHintKey, type EnvRow } from './envRows';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { SecretInput } from '@/components/ui/secret-input';
import { PHONE_FIELD_TEXT } from '@/settings/fieldClasses';

// The fields the two env forms (McpEnvEditForm, McpRemoteAuthForm) share.

interface EnvValueInputProps extends ComponentProps<'input'> {
  readonly secret: boolean;
  readonly showLabel: string;
  readonly hideLabel: string;
}

function EnvValueInput({ hideLabel, secret, showLabel, type, ...props }: EnvValueInputProps) {
  if (secret) {
    return <SecretInput {...props} showLabel={showLabel} hideLabel={hideLabel} />;
  }
  return <Input {...props} type={type} />;
}

export function RemoveButton({
  label,
  onClick,
}: {
  readonly label: string;
  readonly onClick: () => void;
}) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="icon"
      aria-label={label}
      onClick={onClick}
      className="text-text-muted hover:text-danger"
    >
      <Trash2 data-icon aria-hidden="true" className="size-4" />
    </Button>
  );
}

interface EnvFormFooterProps {
  readonly error: string | null;
  readonly pending: boolean;
  readonly onSave: () => void;
  readonly onClose: () => void;
}

export function EnvFormFooter({ error, pending, onSave, onClose }: EnvFormFooterProps) {
  const { t } = useTranslation();
  return (
    <>
      {error === null ? null : (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      )}
      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" disabled={pending} aria-busy={pending} onClick={onSave}>
          {pending ? <Spinner /> : null}
          {t('governance.mcp.env.save')}
        </Button>
        <Button type="button" variant="outline" disabled={pending} onClick={onClose}>
          {t('governance.mcp.env.discard')}
        </Button>
      </div>
    </>
  );
}

interface EnvRowInputProps {
  readonly row: EnvRow;
  readonly label: string;
  readonly fieldId: string;
  readonly onChange: (value: string) => void;
}

/** A row's value field and, under a stored row, the hint that an untouched field keeps it. */
export function EnvRowInput({ row, label, fieldId, onChange }: EnvRowInputProps) {
  const { t } = useTranslation();
  const hint = storedHintKey(row);
  return (
    <>
      <EnvValueInput
        secret={row.secret}
        showLabel={t('secret.show', { label })}
        hideLabel={t('secret.hide', { label })}
        id={fieldId}
        type="text"
        value={row.value}
        onChange={(event) => {
          onChange(event.target.value);
        }}
        placeholder={row.present ? undefined : '-'}
        aria-describedby={hint === null ? undefined : `${fieldId}-hint`}
        className={`min-h-[44px] font-mono text-base ${PHONE_FIELD_TEXT}`}
      />
      {hint === null ? null : (
        <span id={`${fieldId}-hint`} className="text-[0.9rem] text-text-muted">
          {t(hint)}
        </span>
      )}
    </>
  );
}
