import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { fetchMailAlert, setMailAlert, type MailAlertStatus } from './mailAlertApi';

const MAIL_ALERT_KEY = ['settings', 'mail-alert'] as const;

/** The person's alerts on important mail (internal/mailalert); `status.data` is null where there is
 * no database. What a control shows is what the server last kept, so a save that fails leaves it
 * where it was. */
export function useMailAlert() {
  const queryClient = useQueryClient();
  const status = useQuery({ queryKey: MAIL_ALERT_KEY, queryFn: fetchMailAlert, retry: false });
  const save = useMutation({
    mutationFn: setMailAlert,
    // Offline it fails at once: the switch is a consent, and a paused one would be sent later by
    // itself, when the person may have changed their mind.
    networkMode: 'always',
    onSuccess: (next) => {
      queryClient.setQueryData<MailAlertStatus | null>(MAIL_ALERT_KEY, next);
    },
  });
  return { status, save };
}
