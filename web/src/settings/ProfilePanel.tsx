import { useId, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { RefreshCw, Save } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import { patchProfile, type ProfileDoc } from './profileApi';
import {
  formFields,
  hasUnsaved,
  PROFILE_CARDS,
  refusedField,
  textOf,
  type Edits,
  type FieldName,
} from './profileForm';
import { DetailsRow, SettingsCard } from './SettingsRows';
import { PROFILE_KEY, useProfile } from './useProfile';
import { useUnsavedGuard } from './useUnsavedGuard';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Textarea } from '@/components/ui/textarea';

// ProfilePanel is where the operator profile is changed after onboarding's seed form: everything
// the agent reads about the person, vetoes included, rides every turn, so what stops being true
// must be removable. The lists are one comma-separated line each: a list editor apiece would bury
// the fields that carry most of the meaning.

// The IANA zone list is ~400 entries and never changes — built once, and backing a <datalist>
// so the field autocompletes while still accepting anything the server will take.
const TIME_ZONES: readonly string[] = Intl.supportedValuesOf('timeZone');

const HINTS: Partial<Record<FieldName, string>> = {
  customInstructions: 'profile.hints.customInstructions',
  vetoes: 'profile.hints.vetoes',
  ...Object.fromEntries(PROFILE_CARDS.more.map((field) => [field, 'profile.hints.list'])),
};

export function ProfilePanel() {
  const { t } = useTranslation();
  const profile = useProfile();

  // What was read once stays in the form: a later read that fails changes nothing on the page.
  if (profile.data !== undefined) return <ProfileForm stored={profile.data} />;
  if (!profile.isError) {
    return (
      <div role="status" className="flex items-center gap-3 px-3 py-6 text-sm text-text-muted">
        <Spinner />
        {t('profile.loading')}
      </div>
    );
  }
  return (
    <Alert variant="destructive">
      <AlertDescription>
        <span>{t('profile.error')}</span>
        <Button
          type="button"
          variant="outline"
          onClick={() => void profile.refetch()}
          className="mt-3"
        >
          <RefreshCw aria-hidden="true" />
          {t('settings.actions.retry')}
        </Button>
      </AlertDescription>
    </Alert>
  );
}

function ProfileForm({ stored }: { readonly stored: ProfileDoc }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const formId = useId();
  const [edits, setEdits] = useState<Edits>({});
  const [refused, setRefused] = useState<FieldName>();
  const guard = useUnsavedGuard(hasUnsaved(stored, edits));
  const save = useMutation({
    mutationFn: patchProfile,
    // Offline it fails at once, and the text stays: a paused save would be sent later by itself.
    networkMode: 'always',
    // In turn with the choice of the channel: each write is a read and a save.
    scope: { id: 'profile' },
    onSuccess: async (kept) => {
      // A read that is still running is older than what was just saved.
      await queryClient.cancelQueries({ queryKey: PROFILE_KEY });
      queryClient.setQueryData<ProfileDoc>(PROFILE_KEY, kept);
    },
  });

  function type(field: FieldName, typed: string) {
    if (save.isSuccess) save.reset();
    if (field === refused) setRefused(undefined);
    setEdits((current) => {
      const { [field]: _before, ...others } = current;
      // Typed back to what the server says, the field follows the server again.
      return typed === textOf(stored, field) ? others : { ...others, [field]: typed };
    });
  }

  function submit() {
    const sent = edits;
    const fields = formFields(stored, sent);
    setRefused(undefined);
    save.mutate(fields, {
      onSuccess: () => {
        // What was typed while the save was on its way is still unsaved.
        setEdits((current) =>
          Object.fromEntries(
            Object.entries(current).filter(([field, typed]) => sent[field as FieldName] !== typed),
          ),
        );
      },
      onError: () => {
        const field = refusedField(fields);
        if (field === undefined) return;
        setRefused(field);
        const input = document.getElementById(`${formId}-${field}`);
        // A closed card's field takes no focus.
        input?.closest('details')?.setAttribute('open', '');
        input?.focus();
      },
    });
  }

  const field = (name: FieldName) => (
    <ProfileField
      key={name}
      id={`${formId}-${name}`}
      name={name}
      value={edits[name] ?? textOf(stored, name)}
      invalid={name === refused}
      listId={name === 'timezone' ? `${formId}-zones` : undefined}
      onType={(typed) => {
        type(name, typed);
      }}
    />
  );

  return (
    <>
      <p className="px-3 text-[0.9rem] text-text-faint">{t('profile.body')}</p>
      <SettingsCard title={t('settings.profile.who')}>{PROFILE_CARDS.who.map(field)}</SettingsCard>
      <SettingsCard title={t('settings.profile.how')}>{PROFILE_CARDS.how.map(field)}</SettingsCard>
      <SettingsCard>
        <DetailsRow label={t('settings.profile.more')} hint={t('settings.profile.moreHint')}>
          {PROFILE_CARDS.more.map(field)}
        </DetailsRow>
      </SettingsCard>
      <datalist id={`${formId}-zones`}>
        {TIME_ZONES.map((zone) => (
          <option key={zone} value={zone} />
        ))}
      </datalist>

      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" onClick={submit} disabled={save.isPending}>
          {save.isPending ? <Spinner /> : <Save aria-hidden="true" />}
          {t('profile.actions.save')}
        </Button>
        {save.isSuccess && Object.keys(edits).length === 0 ? (
          <span role="status" className="text-[0.9rem] text-text-muted">
            {t('profile.saved')}
          </span>
        ) : null}
      </div>
      {save.isError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('profile.saveError', { message: save.error.message })}
          </AlertDescription>
        </Alert>
      ) : null}
      {guard}
    </>
  );
}

interface ProfileFieldProps {
  readonly id: string;
  readonly name: FieldName;
  readonly value: string;
  readonly invalid: boolean;
  readonly listId: string | undefined;
  readonly onType: (typed: string) => void;
}

function ProfileField({ id, name, value, invalid, listId, onType }: ProfileFieldProps) {
  const { t } = useTranslation();
  const hint = HINTS[name];
  const hintId = `${id}-hint`;
  const shared = {
    id,
    value,
    'aria-invalid': invalid || undefined,
    'aria-describedby': hint === undefined ? undefined : hintId,
  };
  return (
    <div className="flex flex-col gap-2 px-4 py-3">
      <Label htmlFor={id} className="text-[0.9rem] font-medium">
        {t(`profile.fields.${name}`)}
      </Label>
      {name === 'customInstructions' || name === 'vetoes' ? (
        <Textarea
          {...shared}
          rows={3}
          className="text-base md:text-base"
          onChange={(event) => {
            onType(event.target.value);
          }}
        />
      ) : (
        <Input
          {...shared}
          list={listId}
          className="text-base"
          onChange={(event) => {
            onType(event.target.value);
          }}
        />
      )}
      {hint === undefined ? null : (
        <p id={hintId} className="text-[0.9rem] text-text-faint">
          {t(hint)}
        </p>
      )}
    </div>
  );
}
