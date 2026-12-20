import { useEffect, useId, useState } from 'react';
import { RefreshCw, Save, Sparkles, UserRound } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Spinner } from '../components/Spinner';
import {
  emptyProfile,
  fetchProfile,
  formatList,
  parseList,
  saveProfile,
  type DefaultNotify,
  type ProfileDoc,
} from './profileApi';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Label } from '@/components/ui/label';
import { Select } from '@/components/ui/select';
import { Switch } from '@/components/ui/switch';
import { Textarea } from '@/components/ui/textarea';
import { setAnimate, useAnimateAura } from '@/theme/animate';

// ProfilePanel is where the operator profile becomes editable.
//
// Until now it was written exactly once, by the onboarding seed form, and the only fields it
// asked for were six. Everything else the agent reads about the operator — expertise, current
// projects, preferred tone, and the vetoes that ride the always-block as hard rules — had no
// way in and, worse, no way to change: a timezone typed once was wrong the first time you
// travelled, and a veto you no longer want could not be withdrawn.
//
// The lists are one comma-separated line each. Seven list editors would bury the four fields
// that carry most of the meaning, and every entry here is a short phrase.
//
// It is the first pane of every identity's Settings rail: every operator has a profile, only an
// admin has runtime settings.

// The IANA zone list is ~400 entries and never changes — built once, and backing a <datalist>
// so the field autocompletes while still accepting anything the server will take.
const TIME_ZONES: readonly string[] = Intl.supportedValuesOf('timeZone');

type ListField = 'expertise' | 'stack' | 'projects' | 'goals' | 'interests' | 'people' | 'vetoes';
type TextField =
  | 'name'
  | 'role'
  | 'company'
  | 'location'
  | 'timezone'
  | 'lang'
  | 'tonePreference'
  | 'responseLength';

const TEXT_FIELDS: readonly TextField[] = [
  'name',
  'role',
  'company',
  'location',
  'timezone',
  'lang',
  'tonePreference',
  'responseLength',
];

const LIST_FIELDS: readonly ListField[] = [
  'expertise',
  'stack',
  'projects',
  'goals',
  'interests',
  'people',
];

// The order the operator reads them in: "ask" first, then the channels that reach them, then
// the two that reach no one.
const DEFAULT_NOTIFY_ROUTES: readonly DefaultNotify[] = [
  '',
  'telegram',
  'whatsapp',
  'stdout',
  'none',
];

type ListDrafts = Record<ListField, string>;

// What the operator is typing in each list, verbatim. Rendering the parsed list back on every
// keystroke deleted a comma the moment it was typed -- the empty entry after it is exactly
// what parseList drops -- so a second entry could never follow (measured 2026-09-10).
function listDrafts(profile: ProfileDoc): ListDrafts {
  return {
    expertise: formatList(profile.expertise),
    stack: formatList(profile.stack),
    projects: formatList(profile.projects),
    goals: formatList(profile.goals),
    interests: formatList(profile.interests),
    people: formatList(profile.people),
    vetoes: formatList(profile.vetoes),
  };
}

export function ProfilePanel() {
  const { t } = useTranslation();
  const headingId = useId();
  const timezoneListId = useId();
  const [profile, setProfile] = useState<ProfileDoc>(emptyProfile);
  const [drafts, setDrafts] = useState<ListDrafts>(() => listDrafts(emptyProfile()));
  const [status, setStatus] = useState<'loading' | 'ready' | 'error'>('loading');
  const [saving, setSaving] = useState(false);
  const [saved, setSaved] = useState(false);
  const [saveError, setSaveError] = useState<string | undefined>();

  // A profile that arrives from the server replaces both what is stored and what the list
  // fields show: after a load or a save the typed text has no more authority than the server.
  function adopt(loaded: ProfileDoc) {
    setProfile(loaded);
    setDrafts(listDrafts(loaded));
  }

  async function reload() {
    setStatus('loading');
    try {
      adopt(await fetchProfile());
      setStatus('ready');
    } catch {
      setStatus('error');
    }
  }

  useEffect(() => {
    let cancelled = false;
    void fetchProfile()
      .then((loaded) => {
        if (cancelled) return;
        setProfile(loaded);
        setDrafts(listDrafts(loaded));
        setStatus('ready');
      })
      .catch(() => {
        if (!cancelled) setStatus('error');
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // One mutator: every edit clears the "saved" note, so the note can never outlive the state
  // it describes.
  function update(patch: Partial<ProfileDoc>) {
    setSaved(false);
    setProfile((current) => ({ ...current, ...patch }));
  }

  function setList(field: ListField, raw: string) {
    setDrafts((current) => ({ ...current, [field]: raw }));
    update({ [field]: parseList(raw) });
  }

  async function submit() {
    setSaving(true);
    setSaveError(undefined);
    try {
      // The server's normalized answer wins: it trims and drops blanks, so echoing it back
      // into the form shows what was actually stored rather than what was typed.
      adopt(await saveProfile(profile));
      setSaved(true);
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  }

  if (status === 'loading') {
    return (
      <div role="status" className="flex items-center gap-3 py-6 text-sm text-text-muted">
        <Spinner />
        {t('profile.loading')}
      </div>
    );
  }

  if (status === 'error') {
    return (
      <Alert variant="destructive">
        <AlertDescription>
          <span>{t('profile.error')}</span>
          <Button type="button" variant="outline" onClick={() => void reload()} className="mt-3">
            <RefreshCw aria-hidden="true" />
            {t('settings.actions.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    );
  }

  return (
    <section aria-labelledby={headingId} className="flex flex-col gap-4">
      <div className="flex flex-col gap-2">
        <h2 id={headingId} className="flex items-center gap-2 text-[20px] font-semibold text-text">
          <UserRound aria-hidden="true" className="size-5 text-accent-text" />
          {t('profile.heading')}
        </h2>
        <p className="max-w-3xl text-[15.5px] leading-relaxed text-text-muted">
          {t('profile.body')}
        </p>
      </div>

      <div className="grid gap-4 sm:grid-cols-2">
        {TEXT_FIELDS.map((field) => (
          <ProfileTextField
            key={field}
            field={field}
            value={profile[field]}
            listId={field === 'timezone' ? timezoneListId : undefined}
            onChange={(next) => {
              update({ [field]: next });
            }}
          />
        ))}
      </div>
      <datalist id={timezoneListId}>
        {TIME_ZONES.map((zone) => (
          <option key={zone} value={zone} />
        ))}
      </datalist>

      <div className="grid gap-4 sm:grid-cols-2">
        {LIST_FIELDS.map((field) => (
          <ProfileListField
            key={field}
            field={field}
            value={drafts[field]}
            onChange={(next) => {
              setList(field, next);
            }}
          />
        ))}
      </div>

      <ProfileTextArea
        label={t('profile.fields.customInstructions')}
        hint={t('profile.hints.customInstructions')}
        value={profile.customInstructions}
        onChange={(next) => {
          update({ customInstructions: next });
        }}
      />

      <ProfileDefaultNotify
        value={profile.defaultNotify}
        onChange={(next) => {
          update({ defaultNotify: next });
        }}
      />

      <ProfileTextArea
        label={t('profile.fields.vetoes')}
        hint={t('profile.hints.vetoes')}
        value={drafts.vetoes}
        onChange={(next) => {
          setList('vetoes', next);
        }}
      />

      <div className="flex flex-wrap items-center gap-3">
        <Button type="button" onClick={() => void submit()} disabled={saving}>
          {saving ? <Spinner /> : <Save aria-hidden="true" />}
          {t('profile.actions.save')}
        </Button>
        {saved ? (
          <span role="status" className="text-[13px] text-text-muted">
            {t('profile.saved')}
          </span>
        ) : null}
      </div>

      {saveError !== undefined ? (
        <Alert variant="destructive">
          <AlertDescription>{t('profile.saveError', { message: saveError })}</AlertDescription>
        </Alert>
      ) : null}

      <ProfileAnimate />
    </section>
  );
}

/**
 * A choice of this browser, not of the profile: it applies at once and is not saved with it.
 * Laid out as «Non disturbare» is: a heading with its icon and the switch on one row, the pitch under.
 */
function ProfileAnimate() {
  const { t } = useTranslation();
  const headingId = useId();
  const pitchId = useId();
  const animate = useAnimateAura();
  return (
    <section
      aria-labelledby={headingId}
      className="flex max-w-3xl flex-col gap-3 border-t border-border pt-6"
    >
      <div className="flex min-h-11 items-center justify-between gap-3">
        <h2 id={headingId} className="flex items-center gap-2 text-[20px] font-semibold text-text">
          <Sparkles aria-hidden="true" className="size-5 text-accent-text" />
          {t('profile.animate.heading')}
        </h2>
        <Switch
          aria-labelledby={headingId}
          aria-describedby={pitchId}
          checked={animate}
          onCheckedChange={setAnimate}
          className="data-[state=checked]:bg-info"
        />
      </div>
      <p id={pitchId} className="text-[15px] leading-relaxed text-text-muted">
        {t('profile.animate.hint')}
      </p>
    </section>
  );
}

interface FieldProps {
  readonly value: string;
  readonly onChange: (next: string) => void;
}

function ProfileTextField({
  field,
  value,
  listId,
  onChange,
}: FieldProps & { readonly field: TextField; readonly listId: string | undefined }) {
  const { t } = useTranslation();
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t(`profile.fields.${field}`)}</Label>
      <Input
        id={id}
        value={value}
        list={listId}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      />
    </div>
  );
}

function ProfileListField({ field, value, onChange }: FieldProps & { readonly field: ListField }) {
  const { t } = useTranslation();
  const id = useId();
  const hintId = `${id}-hint`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t(`profile.fields.${field}`)}</Label>
      <Input
        id={id}
        value={value}
        aria-describedby={hintId}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      />
      <p id={hintId} className="text-[13px] leading-relaxed text-text-muted">
        {t('profile.hints.list')}
      </p>
    </div>
  );
}

function ProfileTextArea({
  label,
  hint,
  value,
  onChange,
}: FieldProps & { readonly label: string; readonly hint: string }) {
  const id = useId();
  const hintId = `${id}-hint`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Textarea
        id={id}
        rows={3}
        value={value}
        aria-describedby={hintId}
        onChange={(e) => {
          onChange(e.target.value);
        }}
      />
      <p id={hintId} className="text-[13px] leading-relaxed text-text-muted">
        {hint}
      </p>
    </div>
  );
}

function ProfileDefaultNotify({
  value,
  onChange,
}: {
  readonly value: DefaultNotify;
  readonly onChange: (next: DefaultNotify) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const hintId = `${id}-hint`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t('profile.fields.defaultNotify')}</Label>
      <Select
        id={id}
        value={value}
        aria-describedby={hintId}
        options={DEFAULT_NOTIFY_ROUTES.map((route) => ({
          value: route,
          label: t(`profile.defaultNotify.${route === '' ? 'unset' : route}`),
        }))}
        onValueChange={(next) => {
          onChange(next as DefaultNotify);
        }}
      />
      <p id={hintId} className="text-[13px] leading-relaxed text-text-muted">
        {t('profile.hints.defaultNotify')}
      </p>
    </div>
  );
}
