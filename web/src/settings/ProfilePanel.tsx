import { useId, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { RefreshCw, Save } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import { useUnsavedGuard } from '../shell/area/useUnsavedGuard';
import { patchProfile, type ProfileDoc } from './profileApi';
import { afterSave, typedInto, type Draft } from './draft';
import {
  cleanOf,
  editedFields,
  fieldText,
  PROFILE_CARDS,
  refusal,
  textOf,
  type Edits,
  type FieldName,
  type Refusal,
} from './profileForm';
import { DetailsRow, SettingsCard } from './SettingsRows';
import { PROFILE_KEY, useProfile } from './useProfile';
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
  company: 'profile.hints.company',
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
  const [refused, setRefused] = useState<Refusal>();
  const changes = editedFields(stored, edits);
  const dirty = Object.keys(changes).length > 0;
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
  const guard = useUnsavedGuard(
    dirty,
    {
      isPending: save.isPending,
      isError: save.isError,
      unsent: save.isPending && JSON.stringify(changes) !== JSON.stringify(save.variables),
    },
    // A refusal that came under the question is then scrolled to and read out.
    refused === undefined ? undefined : `${formId}-${refused.field}`,
  );

  function type(name: FieldName, typed: string) {
    if (save.isSuccess) save.reset();
    // A refused field that is being corrected takes its failure with it.
    if (name === refused?.field) {
      save.reset();
      setRefused(undefined);
    }
    setEdits((current) => ({
      ...current,
      [name]: typedInto(current[name], typed, textOf(stored, name), cleanOf(stored, name)),
    }));
  }

  function submit() {
    const sent = edits;
    setRefused(undefined);
    save.mutate(changes, {
      onSuccess: (kept) => {
        setEdits((current) => {
          const next: [FieldName, Draft | undefined][] = Object.keys(changes).map((key) => {
            const name = key as FieldName;
            const typed = sent[name]?.typed ?? '';
            return [name, afterSave(current[name], typed, textOf(kept, name), cleanOf(kept, name))];
          });
          return { ...current, ...Object.fromEntries(next) };
        });
      },
      onError: () => {
        const found = refusal(changes);
        if (found === undefined) return;
        setRefused(found);
        const input = document.getElementById(`${formId}-${found.field}`);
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
      value={fieldText(stored, edits, name)}
      error={
        name === refused?.field
          ? t(`profile.refused.${refused.bound}`, {
              field: t(`profile.fields.${name}`),
              max: refused.max,
            })
          : undefined
      }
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
        <Button type="button" onClick={submit} disabled={save.isPending || !dirty}>
          {save.isPending ? <Spinner /> : <Save aria-hidden="true" />}
          {t('profile.actions.save')}
        </Button>
        {save.isSuccess && !dirty ? (
          <span role="status" className="text-[0.9rem] text-text-muted">
            {t('profile.saved')}
          </span>
        ) : null}
      </div>
      {save.isError && dirty && refused === undefined ? (
        <Alert variant="destructive">
          <AlertDescription>{t('profile.saveError')}</AlertDescription>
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
  /** Why the server refused what is in the field. */
  readonly error: string | undefined;
  readonly listId: string | undefined;
  readonly onType: (typed: string) => void;
}

function ProfileField({ id, name, value, error, listId, onType }: ProfileFieldProps) {
  const { t } = useTranslation();
  const hint = HINTS[name];
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;
  const describedBy = [error === undefined ? '' : errorId, hint === undefined ? '' : hintId]
    .join(' ')
    .trim();
  const shared = {
    id,
    value,
    'aria-invalid': error === undefined ? undefined : true,
    'aria-describedby': describedBy === '' ? undefined : describedBy,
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
      {error === undefined ? null : (
        <p id={errorId} role="alert" className="text-[0.9rem] text-danger">
          {error}
        </p>
      )}
      {hint === undefined ? null : (
        <p id={hintId} className="text-[0.9rem] text-text-faint">
          {t(hint)}
        </p>
      )}
    </div>
  );
}
