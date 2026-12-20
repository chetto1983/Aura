import { useId, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { HttpError } from '../../../api/json';
import { Spinner } from '../../../components/Spinner';
import { ProviderAppField, ProviderSelect } from './ProviderAppField';
import { PROVIDER_APPS, type ProviderAppDef } from './providerApps';
import {
  listProviderApps,
  PROVIDER_APPS_KEY,
  saveProviderApp,
  type ProviderApp,
  type ProviderAppInput,
} from './providerAppsApi';
import { Button } from '@/components/ui/button';

// ProviderAppsPanel is the admin's OAuth client per managed provider, set once and handed to Posta,
// where every member's Google or Microsoft sign-in rides on it. The secret field is never
// pre-filled — the server never returns it — and an empty one keeps the stored secret. Once every
// provider is configured the panel starts collapsed; it opens by itself, on the first provider
// still missing its app, while one is. Both are decided when the list first loads: a save that
// completes the set must not fold the panel or switch the form under the admin's "Saved.".

export function ProviderAppsPanel() {
  const apps = useQuery({
    queryKey: PROVIDER_APPS_KEY,
    queryFn: listProviderApps,
    retry: false,
  });
  return apps.isSuccess ? <ProviderApps apps={apps.data} /> : null;
}

function ProviderApps({ apps }: { readonly apps: readonly ProviderApp[] }) {
  const { t } = useTranslation();
  const selectId = useId();
  const appOf = (def: ProviderAppDef) => apps.find((a) => a.provider === def.id);
  const configured = PROVIDER_APPS.filter((def) => appOf(def)?.configured).length;
  const [open, setOpen] = useState(() => configured < PROVIDER_APPS.length);
  const [selected, setSelected] = useState(
    () => (PROVIDER_APPS.find((def) => !appOf(def)?.configured) ?? PROVIDER_APPS[0])?.id,
  );
  const current = PROVIDER_APPS.find((def) => def.id === selected);

  function statusOf(def: ProviderAppDef): string {
    const status = appOf(def)?.configured ? 'configured' : 'notConfigured';
    return `${t(def.labelKey)} · ${t(`settings.mail.providerApps.${status}`)}`;
  }

  return (
    <details
      open={open}
      onToggle={(event) => {
        setOpen(event.currentTarget.open);
      }}
      className="max-w-3xl rounded-md border border-border bg-surface px-3 py-3"
    >
      <summary className="cursor-pointer text-[13px] font-semibold text-text-muted">
        {t('settings.mail.providerApps.heading')} ·{' '}
        <span className="font-normal">
          {t('settings.mail.providerApps.summary', {
            configured,
            total: PROVIDER_APPS.length,
          })}
        </span>
      </summary>
      <div className="mt-3 flex flex-col gap-3">
        <p className="text-[13px] text-text-muted">{t('settings.mail.providerApps.intro')}</p>
        {current ? (
          <>
            <ProviderSelect
              id={selectId}
              value={current.id}
              onChange={setSelected}
              providers={PROVIDER_APPS}
              optionLabel={statusOf}
            />
            <ProviderAppForm key={current.id} def={current} app={appOf(current)} />
          </>
        ) : null}
      </div>
    </details>
  );
}

function ProviderAppForm({
  def,
  app,
}: {
  readonly def: ProviderAppDef;
  readonly app: ProviderApp | undefined;
}) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const idPrefix = useId();
  const [values, setValues] = useState<Record<string, string>>(() => ({
    clientId: app?.clientId ?? '',
    tenantId: app?.tenantId ?? '',
    clientSecret: '',
  }));

  const save = useMutation({
    mutationFn: () => {
      const secret = (values.clientSecret ?? '').trim();
      const input: ProviderAppInput = {
        clientId: (values.clientId ?? '').trim(),
        ...(def.fields.some((f) => f.key === 'tenantId')
          ? { tenantId: (values.tenantId ?? '').trim() }
          : {}),
        ...(secret !== '' ? { clientSecret: secret } : {}),
      };
      return saveProviderApp(def.id, input);
    },
    onSuccess: () => {
      setValues((prev) => ({ ...prev, clientSecret: '' }));
      void queryClient.invalidateQueries({ queryKey: PROVIDER_APPS_KEY });
    },
  });

  function hintFor(key: string, hintKey: string | undefined): string | undefined {
    if (key === 'clientSecret' && app?.secretSet)
      return t('settings.mail.providerApps.secretStored');
    return hintKey !== undefined ? t(hintKey) : undefined;
  }

  return (
    <form
      className="flex flex-col gap-2 rounded-md border border-border-strong bg-surface-2 px-3 py-3"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      {def.fields.map((field) => (
        <ProviderAppField
          key={field.key}
          id={`${idPrefix}-${field.key}`}
          label={t(field.labelKey)}
          type={field.type}
          value={values[field.key] ?? ''}
          onChange={(v) => {
            setValues((prev) => ({ ...prev, [field.key]: v }));
          }}
          hint={hintFor(field.key, field.hintKey)}
        />
      ))}
      {app?.redirectUri ? (
        <>
          <p className="text-[13px] font-semibold text-text">
            {t('settings.mail.providerApps.redirectHeading')}
          </p>
          <p className="break-all font-mono text-[13px] text-text">{app.redirectUri}</p>
          <p className="text-[13px] text-text-muted">
            {t('settings.mail.providerApps.redirectHint')}
          </p>
        </>
      ) : null}
      <Button
        type="submit"
        disabled={save.isPending}
        aria-busy={save.isPending}
        className="self-start text-[13px]"
      >
        {save.isPending ? <Spinner /> : null}
        {t('settings.mail.providerApps.save')}
      </Button>
      {save.isError ? (
        <p role="alert" className="text-[13px] text-danger">
          {save.error instanceof HttpError && save.error.reason !== ''
            ? save.error.reason
            : t('governance.error')}
        </p>
      ) : null}
      {save.isSuccess ? (
        <p role="status" className="text-[13px] text-success">
          {t('settings.mail.providerApps.saved')}
        </p>
      ) : null}
    </form>
  );
}
