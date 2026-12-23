import { useRef, useState } from 'react';
import { LogOut } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

/** Sign-out behind a question: on a phone one stray touch on the icon ended the session. */
export function LogoutButton({
  pending,
  onLogout,
  labelled = false,
}: {
  /** A row with its words, for a sheet. */
  readonly labelled?: boolean;
  readonly pending: boolean;
  readonly onLogout: () => void;
}) {
  const { t } = useTranslation();
  const [asking, setAsking] = useState(false);
  // The dialog can still be on screen, leaving, when a second press lands on it.
  const answered = useRef(false);
  const label = t('shell.logout');

  return (
    <ConfirmDialog
      open={asking}
      onOpenChange={(next) => {
        if (next) answered.current = false;
        setAsking(next);
      }}
      trigger={
        <Button
          data-slot="button"
          type="button"
          variant={labelled ? 'ghost' : 'outline'}
          size={labelled ? 'default' : 'icon'}
          aria-label={label}
          aria-busy={pending}
          title={label}
          disabled={pending}
          className={`text-text-muted hover:border-border-strong hover:text-text disabled:cursor-wait ${
            labelled ? 'min-h-12 w-full justify-start gap-3 px-3 text-[0.95rem] font-medium' : ''
          }`}
        >
          <LogOut data-icon="icon" aria-hidden="true" focusable="false" />
          {labelled ? label : null}
        </Button>
      }
      title={t('shell.logoutConfirm.title')}
      cancelLabel={t('shell.logoutConfirm.cancel')}
      confirmLabel={t('shell.logoutConfirm.confirm')}
      confirmVariant="default"
      onConfirm={() => {
        if (answered.current) return;
        answered.current = true;
        setAsking(false);
        onLogout();
      }}
    />
  );
}
