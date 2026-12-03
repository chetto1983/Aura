import type { ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { KeyRound } from 'lucide-react';
import { useCapabilities } from '../admin/useAdmin';
import { LanguageSwitcher } from '../i18n/LanguageSwitcher';
import { useLogoutSession } from '../shell/useLogoutSession';
import { PasswordChangeForm } from './PasswordChangeForm';
import { goToSignIn } from './passwordChangeApi';
import { RouteSkeletonFallback } from '@/components/skeleton';
import { Button } from '@/components/ui/button';
import { Card } from '@/components/ui/card';

/**
 * Mounts the cockpit only once /api/me says its password is the person's own. An identity an
 * admin created with a password meets the change screen first: the server refuses every other
 * route to it (password_change_required) until the change goes through.
 */
export function PasswordChangeGate({ children }: { readonly children: ReactNode }) {
  const { passwordChangeRequired, isLoading } = useCapabilities();
  if (isLoading) return <RouteSkeletonFallback />;
  return passwordChangeRequired ? <RequiredPasswordChange /> : children;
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
