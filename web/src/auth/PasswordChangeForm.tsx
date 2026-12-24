import { useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { ariaInvalid } from '../a11y/aria';
import { HttpError } from '../api/json';
import { PASSWORD_MIN_LENGTH, changePassword } from './passwordChangeApi';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { Label } from '@/components/ui/label';
import { SecretInput } from '@/components/ui/secret-input';

type FormError =
  | 'currentRequired'
  | 'newRequired'
  | 'tooShort'
  | 'mismatch'
  | 'wrongCurrent'
  | 'samePassword'
  | 'failed';

// Long enough to read the notice: the change ended every session, so the next screen is sign-in.
const NOTICE_MS = 2500;

const CURRENT_ERRORS: readonly FormError[] = ['currentRequired', 'wrongCurrent'];
const NEW_ERRORS: readonly FormError[] = ['newRequired', 'tooShort', 'mismatch', 'samePassword'];

function refusalOf(err: unknown): FormError {
  if (!(err instanceof HttpError) || err.status !== 400) return 'failed';
  if (err.reason === 'wrong_current_password') return 'wrongCurrent';
  if (err.reason === 'same_password') return 'samePassword';
  return 'failed';
}

interface PasswordChangeFormProps {
  /** Runs once the change is shown as done; the session it ran in no longer exists. */
  readonly onDone: () => void;
}

/** The current password, the new one twice. Nothing is sent until the new pair is valid. */
export function PasswordChangeForm({ onDone }: PasswordChangeFormProps) {
  const { t } = useTranslation();
  const ids = { current: useId(), next: useId(), confirm: useId(), error: useId() };
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [error, setError] = useState<FormError | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const [changed, setChanged] = useState(false);
  // State alone lets a second submit through before the re-render disables the button.
  const inFlight = useRef(false);

  useEffect(() => {
    if (!changed) return;
    const timer = window.setTimeout(onDone, NOTICE_MS);
    return () => {
      window.clearTimeout(timer);
    };
  }, [changed, onDone]);

  function invalidInput(): FormError | null {
    if (current === '') return 'currentRequired';
    if (next === '') return 'newRequired';
    if (next.length < PASSWORD_MIN_LENGTH) return 'tooShort';
    if (next !== confirm) return 'mismatch';
    return null;
  }

  async function submit() {
    if (inFlight.current) return;
    const invalid = invalidInput();
    setError(invalid);
    if (invalid !== null) return;
    inFlight.current = true;
    setSubmitting(true);
    try {
      await changePassword(current, next);
      setCurrent('');
      setNext('');
      setConfirm('');
      setChanged(true);
    } catch (err) {
      setError(refusalOf(err));
    } finally {
      inFlight.current = false;
      setSubmitting(false);
    }
  }

  if (changed) {
    return (
      // Both places that show this form are cards, with the border already.
      <Alert role="status" className="border-0 px-0">
        <AlertDescription>{t('settings.security.password.changed')}</AlertDescription>
      </Alert>
    );
  }

  const fieldInvalid = (field: readonly FormError[]) =>
    error !== null && field.includes(error) ? error : null;
  const describedBy = (field: readonly FormError[]) =>
    fieldInvalid(field) === null ? undefined : ids.error;
  const fieldClass = 'min-h-[var(--row-h)] bg-surface-2 text-sm';

  return (
    <form
      noValidate
      aria-busy={submitting}
      aria-label={t('settings.security.password.title')}
      className="flex flex-col gap-3"
      onSubmit={(event) => {
        event.preventDefault();
        void submit();
      }}
    >
      <div className="flex flex-col gap-1">
        <Label htmlFor={ids.current}>{t('settings.security.password.currentLabel')}</Label>
        <SecretInput
          id={ids.current}
          name="current_password"
          autoComplete="current-password"
          value={current}
          onChange={(event) => {
            setCurrent(event.target.value);
          }}
          showLabel={t('secret.show', { label: t('settings.security.password.currentLabel') })}
          hideLabel={t('secret.hide', { label: t('settings.security.password.currentLabel') })}
          aria-invalid={ariaInvalid(fieldInvalid(CURRENT_ERRORS) !== null)}
          aria-describedby={describedBy(CURRENT_ERRORS)}
          className={fieldClass}
        />
      </div>
      <div className="flex flex-col gap-1">
        <Label htmlFor={ids.next}>{t('settings.security.password.newLabel')}</Label>
        <SecretInput
          id={ids.next}
          name="new_password"
          autoComplete="new-password"
          value={next}
          onChange={(event) => {
            setNext(event.target.value);
          }}
          showLabel={t('secret.show', { label: t('settings.security.password.newLabel') })}
          hideLabel={t('secret.hide', { label: t('settings.security.password.newLabel') })}
          aria-invalid={ariaInvalid(fieldInvalid(NEW_ERRORS) !== null)}
          aria-describedby={describedBy(NEW_ERRORS)}
          className={fieldClass}
        />
        <p className="text-[0.9rem] text-text-muted">
          {t('settings.security.password.hint', { min: PASSWORD_MIN_LENGTH })}
        </p>
      </div>
      <div className="flex flex-col gap-1">
        <Label htmlFor={ids.confirm}>{t('settings.security.password.confirmLabel')}</Label>
        <SecretInput
          id={ids.confirm}
          name="confirm_password"
          autoComplete="new-password"
          value={confirm}
          onChange={(event) => {
            setConfirm(event.target.value);
          }}
          showLabel={t('secret.show', { label: t('settings.security.password.confirmLabel') })}
          hideLabel={t('secret.hide', { label: t('settings.security.password.confirmLabel') })}
          aria-invalid={ariaInvalid(error === 'mismatch')}
          aria-describedby={error === 'mismatch' ? ids.error : undefined}
          className={fieldClass}
        />
      </div>
      {error === null ? null : (
        <p id={ids.error} role="alert" className="text-[0.9rem] text-danger">
          {t(`settings.security.password.${error}`, { min: PASSWORD_MIN_LENGTH })}
        </p>
      )}
      <Button type="submit" disabled={submitting} className="w-fit">
        {submitting
          ? t('settings.security.password.submitting')
          : t('settings.security.password.submit')}
      </Button>
    </form>
  );
}
