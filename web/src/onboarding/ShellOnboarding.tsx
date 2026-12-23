import { Suspense, lazy } from 'react';
import { useTranslation } from 'react-i18next';
import type { useFirstRunGate } from './useFirstRunGate';

const OnboardingWizard = lazy(() => import('./OnboardingWizard'));
const FirstRunSetup = lazy(() => import('./FirstRunSetup'));

/** The two full-screen overlays over the shell (D-04), each a lazy chunk and neither a page: the
 *  wizard an explicit trigger opens, and first-run setup. */
export function ShellOnboarding({
  wizardOpen,
  onWizardClose,
  firstRun,
}: {
  readonly wizardOpen: boolean;
  readonly onWizardClose: () => void;
  readonly firstRun: ReturnType<typeof useFirstRunGate>;
}) {
  const { t } = useTranslation();
  const starting = (
    <div
      role="status"
      className="fixed inset-0 z-50 grid place-items-center bg-bg text-sm text-text-muted"
    >
      {t('onboarding.starting')}
    </div>
  );
  return (
    <>
      {wizardOpen ? (
        <Suspense fallback={starting}>
          <OnboardingWizard onClose={onWizardClose} />
        </Suspense>
      ) : null}
      {firstRun.open ? (
        <Suspense fallback={starting}>
          <FirstRunSetup
            onClose={firstRun.close}
            profileRequired={firstRun.status?.required ?? true}
            routeRequired={firstRun.status?.routeRequired ?? false}
          />
        </Suspense>
      ) : null}
    </>
  );
}
