import { useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';
import { useCapabilities } from '../admin/useAdmin';
import { LanguageSwitcher } from '../i18n/LanguageSwitcher';
import { ErrorPage } from '../RouteErrorView';
import { useLogoutSession } from '../shell/useLogoutSession';
import { PasswordChangeForm } from './PasswordChangeForm';
import { goToSignIn } from './passwordChangeApi';
import { RouteSkeletonFallback } from '@/components/skeleton';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';

const RETRY_EVERY_MS = 5_000;

/**
 * Mounts the cockpit only once /api/me has answered and says its password is the person's own.
 * While it has not answered the gate keeps the place and asks again by itself; an answer it
 * already has survives a later read that fails. An ended session is not such a failure: the
 * skeleton stays while the page leaves for /login. An identity an admin created with a password
 * meets the change screen first: the server refuses every other route to it
 * (password_change_required) until the change goes through.
 */
export function PasswordChangeGate({ children }: { readonly children: ReactNode }) {
  const { passwordChangeRequired, answered, unanswered, retry, fetching } = useCapabilities({
    retryEvery: RETRY_EVERY_MS,
  });
  const { t } = useTranslation();
  // The button's own request only: the automatic ones leave the page as it is.
  const [asking, setAsking] = useState(false);
  if (answered) return passwordChangeRequired ? <RequiredPasswordChange /> : children;
  if (!unanswered) return <RouteSkeletonFallback />;
  return (
    <ErrorPage
      quiet
      title={t('errorBoundary.unanswered')}
      action={{
        label: t('errorBoundary.retry'),
        busy: asking && fetching,
        run: () => {
          setAsking(true);
          void retry().finally(() => {
            setAsking(false);
          });
        },
      }}
    />
  );
}

function RequiredPasswordChange() {
  const { t } = useTranslation();
  const { logout, logoutPending } = useLogoutSession();
  return (
    <main className="grid min-h-dvh place-items-center bg-bg px-6 py-8 text-text">
      <Card className="w-full max-w-md gap-5 rounded-[var(--radius-xl)] bg-surface p-5 shadow-[0_28px_90px_rgb(0_0_0_/_0.34)] sm:p-6">
        <div className="flex justify-end">
          <LanguageSwitcher />
        </div>
        <div className="flex flex-col gap-2">
          <h1 className="flex items-center gap-2 text-[20px] font-semibold text-text">
            <KeyRound aria-hidden="true" className="size-5 text-accent-text" />
            {t('settings.security.password.requiredTitle')}
          </h1>
          <p className="text-sm text-text-muted">
            {t('settings.security.password.requiredDescription')}
          </p>
        </div>
        <PasswordChangeForm onDone={goToSignIn} />
        <Button
          type="button"
          variant="ghost"
          disabled={logoutPending}
          onClick={() => void logout()}
          className="w-fit text-sm text-text-muted"
        >
          {t('settings.security.password.signOut')}
        </Button>
      </Card>
    </main>
  );
}
