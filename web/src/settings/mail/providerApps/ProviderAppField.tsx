import { useTranslation } from 'react-i18next';
import type { ManagedProviderId, ProviderAppDef } from './providerApps';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select } from '@/components/ui/select';
import { SecretInput } from '@/components/ui/secret-input';

// The provider-app form's controls. Their ids come from the caller's useId, so a label never points
// at another form's field.

export function ProviderSelect({
  id,
  value,
  onChange,
  providers,
  optionLabel,
}: {
  readonly id: string;
  readonly value: ManagedProviderId;
  readonly onChange: (value: ManagedProviderId) => void;
  readonly providers: readonly ProviderAppDef[];
  readonly optionLabel: (def: ProviderAppDef) => string;
}) {
  const { t } = useTranslation();
  return (
    <div className="flex flex-col gap-1">
      <Label htmlFor={id} className="text-[0.9rem] font-semibold text-text">
        {t('settings.mail.providerApps.providerLabel')}
      </Label>
      <Select
        id={id}
        value={value}
        onValueChange={(next) => {
          onChange(next as ManagedProviderId);
        }}
        options={providers.map((p) => ({ value: p.id, label: optionLabel(p) }))}
      />
    </div>
  );
}

export function ProviderAppField({
  id,
  label,
  value,
  onChange,
  hint,
  type,
}: {
  readonly id: string;
  readonly label: string;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly hint: string | undefined;
  readonly type: 'text' | 'password';
}) {
  const { t } = useTranslation();
  const hintId = `${id}-hint`;
  const describedBy = hint !== undefined ? hintId : undefined;
  return (
    <div className="flex flex-col gap-1">
      <Label htmlFor={id} className="text-[0.9rem] font-semibold text-text">
        {label}
      </Label>
      {type === 'password' ? (
        <SecretInput
          id={id}
          value={value}
          onChange={(event) => {
            onChange(event.target.value);
          }}
          showLabel={t('secret.show', { label })}
          hideLabel={t('secret.hide', { label })}
          aria-describedby={describedBy}
          className="bg-surface-3 font-mono text-[0.9rem]"
        />
      ) : (
        <Input
          id={id}
          type="text"
          value={value}
          onChange={(event) => {
            onChange(event.target.value);
          }}
          aria-describedby={describedBy}
          className="bg-surface-3 font-mono text-[0.9rem]"
        />
      )}
      {hint !== undefined ? (
        <span id={hintId} className="text-[0.9rem] text-text-muted">
          {hint}
        </span>
      ) : null}
    </div>
  );
}
