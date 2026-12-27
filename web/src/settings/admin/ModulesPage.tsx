import { useId, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { HttpError } from '../../api/json';
import { CopyTextButton } from '../CopyTextButton';
import {
  MODULES_QUERY_KEY,
  fetchModules,
  isSettling,
  modulesRefetchInterval,
  saveLicence,
  switchModule,
  type ModuleStatus,
} from '../modulesApi';
import {
  ActionRow,
  CardAlert,
  CardBlock,
  SettingsCard,
  SwitchRow,
  TextRow,
  ValueRow,
} from '../SettingsRows';
import { Spinner } from '@/components/Spinner';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';

/** The modules of this installation, and the licence that says which it may use. */
export function ModulesPage() {
  const { t } = useTranslation();
  const query = useQuery({
    queryKey: MODULES_QUERY_KEY,
    queryFn: fetchModules,
    retry: false,
    refetchOnWindowFocus: true, // another administrator may have switched one meanwhile
    refetchInterval: (q) => modulesRefetchInterval(q.state.data),
  });
  const { data } = query;
  if (data === undefined) {
    return (
      <SettingsCard>
        {query.isPending ? (
          <TextRow>
            <Spinner />
          </TextRow>
        ) : (
          <CardAlert>{t('settings.modulesPage.readError')}</CardAlert>
        )}
      </SettingsCard>
    );
  }
  return (
    <>
      <SettingsCard hint={t('settings.modulesPage.keepsData')}>
        {data.modules.map((module) => (
          <ModuleRow key={module.name} module={module} />
        ))}
      </SettingsCard>
      <SettingsCard
        title={t('settings.modulesPage.licence')}
        hint={t('settings.modulesPage.codeUse')}
      >
        {data.customer === '' ? null : (
          <ValueRow label={t('settings.modulesPage.customer')} value={data.customer} />
        )}
        <ActionRow label={t('settings.modulesPage.code')} hint={data.installation}>
          <CopyTextButton text={data.installation} label={t('settings.modulesPage.copy')} />
        </ActionRow>
        <LicenceForm replaces={data.customer !== ''} />
      </SettingsCard>
    </>
  );
}

/** What either write changes: this page, and the pages the cockpit lists. */
function useReadAgain() {
  const client = useQueryClient();
  return () =>
    Promise.all([
      client.invalidateQueries({ queryKey: MODULES_QUERY_KEY }),
      client.invalidateQueries({ queryKey: ['me'] }),
    ]);
}

/** The last day that is whole before `until`: a trial ends at the hour it began, a licence at
 * 23:59:59 of its last day. */
function lastWholeDay(until: string): Date {
  return new Date(Date.parse(until) - (24 * 60 * 60 - 1) * 1000);
}

/** One sentence: where the module is going, what keeps it from running, or why it may be on. */
function useModuleSentence(module: ModuleStatus): string {
  const { t, i18n } = useTranslation();
  if (isSettling(module)) {
    return t(`settings.modulesPage.${module.on ? 'starting' : 'stopping'}`);
  }
  if (module.on && (module.state === 'missing' || module.state === 'start_failed')) {
    return t(`settings.modulesPage.${module.state}`);
  }
  if (module.until === undefined) return t(`settings.modulesPage.reason.${module.reason}`);
  const date = new Intl.DateTimeFormat(i18n.language, { dateStyle: 'long' }).format(
    lastWholeDay(module.until),
  );
  const reason = module.reason === 'licensed' ? 'licensedUntil' : module.reason;
  return t(`settings.modulesPage.reason.${reason}`, { date });
}

function ModuleRow({ module }: { readonly module: ModuleStatus }) {
  const { t } = useTranslation();
  const sentence = useModuleSentence(module);
  const turn = useMutation({
    mutationFn: (on: boolean) => switchModule(module.name, on),
    // Offline it fails at once: a paused one would switch the module later, unasked.
    networkMode: 'always',
    onSettled: useReadAgain(),
  });
  return (
    <SwitchRow
      label={t(`settings.modulesPage.names.${module.name}`)}
      hint={`${t(`settings.modulesPage.about.${module.name}`)} ${sentence}`}
      checked={turn.isPending ? turn.variables : module.on}
      busy={turn.isPending}
      disabled={!module.allowed}
      error={turn.isError ? t('settings.modulesPage.switchError') : undefined}
      onChange={(on) => {
        turn.mutate(on);
      }}
    />
  );
}

const REFUSALS = [
  'licence_malformed',
  'licence_several',
  'licence_signature',
  'licence_other_installation',
  'licence_expired',
  'licence_older',
] as const;

function refusal(error: unknown) {
  if (!(error instanceof HttpError)) return 'other';
  return REFUSALS.find((word) => word === error.reason) ?? 'other';
}

function LicenceForm({ replaces }: { readonly replaces: boolean }) {
  const { t } = useTranslation();
  const id = useId();
  const fileRef = useRef<HTMLInputElement>(null);
  const [text, setText] = useState('');
  const readAgain = useReadAgain();
  const save = useMutation({
    mutationFn: saveLicence,
    networkMode: 'always',
    onSuccess: async () => {
      setText('');
      await readAgain();
    },
  });

  function change(next: string) {
    setText(next);
    save.reset();
  }

  return (
    <CardBlock>
      <Label htmlFor={id}>
        {t(replaces ? 'settings.modulesPage.replace' : 'settings.modulesPage.paste')}
      </Label>
      <Textarea
        id={id}
        rows={4}
        spellCheck={false}
        value={text}
        aria-invalid={save.isError || undefined}
        aria-describedby={save.isError ? `${id}-error` : undefined}
        onChange={(event) => {
          change(event.target.value);
        }}
        className="font-mono text-[0.9rem]"
      />
      {save.isError ? (
        <p id={`${id}-error`} role="alert" className="text-[0.9rem] text-danger">
          {t(`settings.modulesPage.refusal.${refusal(save.error)}`)}
        </p>
      ) : null}
      {save.isSuccess ? (
        <p role="status" className="text-[0.9rem] text-text-faint">
          {t('settings.modulesPage.saved')}
        </p>
      ) : null}
      <div className="flex flex-wrap gap-3">
        <Button
          type="button"
          disabled={text.trim() === '' || save.isPending}
          aria-busy={save.isPending || undefined}
          onClick={() => {
            save.mutate(text);
          }}
        >
          {save.isPending ? <Spinner /> : null}
          {t('settings.modulesPage.use')}
        </Button>
        <Button type="button" variant="outline" onClick={() => fileRef.current?.click()}>
          {t('settings.modulesPage.choose')}
        </Button>
        <input
          ref={fileRef}
          type="file"
          hidden
          data-testid="licence-file"
          onChange={(event) => {
            const file = event.target.files?.[0];
            // Emptied, so that the same file chosen again is a change.
            event.target.value = '';
            if (file !== undefined) void file.text().then(change);
          }}
        />
      </div>
    </CardBlock>
  );
}
