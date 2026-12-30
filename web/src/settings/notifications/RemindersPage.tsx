import { useMutation, useQueryClient } from '@tanstack/react-query';
import { useTranslation } from 'react-i18next';
import { patchProfile, routeLabelKey, type DefaultNotify, type ProfileDoc } from '../profileApi';
import { ActionRow, ChoiceRows, SettingsCard } from '../SettingsRows';
import { PROFILE_KEY, useProfile } from '../useProfile';
import { Button } from '@/components/ui/button';

// Where followed mails are told, and where reminders and scheduled results go when a request names no
// channel. A choice is kept at once, in the person's profile.

// The order a person reads them in: "ask" first, then the channels, then Aura herself, which reaches
// their devices too, and last the one that reaches no one.
const ROUTES: readonly DefaultNotify[] = ['', 'telegram', 'whatsapp', 'stdout', 'none'];

export function RemindersPage() {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const profile = useProfile();
  const save = useMutation({
    mutationFn: (defaultNotify: DefaultNotify) => patchProfile({ defaultNotify }),
    // Offline it fails at once: a paused one would show a choice nobody kept, and save it later.
    networkMode: 'always',
    // One at a time, in the order they were chosen: each write is a read and a save.
    scope: { id: 'profile' },
    onSuccess: (kept) => {
      queryClient.setQueryData<ProfileDoc>(PROFILE_KEY, kept);
    },
    onError: () => queryClient.invalidateQueries({ queryKey: PROFILE_KEY }),
  });

  if (profile.data === undefined) {
    if (!profile.isError) return null;
    return (
      <SettingsCard>
        <div role="alert">
          <ActionRow label={t('profile.error')}>
            <Button variant="outline" onClick={() => void profile.refetch()}>
              {t('settings.actions.retry')}
            </Button>
          </ActionRow>
        </div>
      </SettingsCard>
    );
  }

  const chosen = save.isPending ? save.variables : profile.data.defaultNotify;
  return (
    <div className="flex flex-col gap-2">
      <SettingsCard>
        <ChoiceRows
          label={t('settings.pages.reminders')}
          value={chosen}
          options={ROUTES.map((route) => ({ value: route, label: t(routeLabelKey(route)) }))}
          onChange={(route) => {
            // What a read that is still running finds is older than the choice.
            void queryClient.cancelQueries({ queryKey: PROFILE_KEY });
            save.mutate(route);
          }}
        />
      </SettingsCard>
      {save.isError ? (
        <p role="alert" className="px-3 text-[0.9rem] text-danger">
          {t('settings.notifications.error')}
        </p>
      ) : null}
      {chosen === 'whatsapp' ? (
        <p className="px-3 text-[0.9rem]">{t('settings.notifications.followedOnWhatsApp')}</p>
      ) : null}
      <p className="px-3 text-[0.9rem] text-text-faint">{t('profile.hints.defaultNotify')}</p>
    </div>
  );
}
