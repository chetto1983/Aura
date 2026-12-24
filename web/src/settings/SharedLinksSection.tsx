import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { RefreshCw } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { RevokeConfirmDialog } from '../chat/share/RevokeConfirmDialog';
import { ShareLinkRow } from '../chat/share/ShareLinkRow';
import { listShares, revokeShare } from '../chat/share/shareApi';
import { selectActiveShares } from '../chat/share/useThreadShares';
import { Spinner } from '../components/Spinner';
import { PressRow, SettingsCard, TextRow } from './SettingsRows';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';
import { ConfirmDialog } from '@/components/ui/confirm-dialog';

// SharedLinksSection is the «Link condivisi» page: every share link the owner holds, across every
// conversation (D-01/D-14), newest first, each closed on its own or all together.
//
// NO BULK ENDPOINT: internal/agui/share_api.go has no bulk-revoke route, so "Revoke all" sends one
// request per listed link, via Promise.allSettled so that one failure does not stop the others.
//
// NO CONVERSATION TITLE: the list response carries no conversation identifier (see
// ShareLinkRow.tsx), so the rows here have no title.

const SHARES_KEY = ['shares'];

export function SharedLinksSection() {
  const { t } = useTranslation();
  const client = useQueryClient();
  const query = useQuery({
    queryKey: SHARES_KEY,
    queryFn: ({ signal }) => listShares(undefined, signal),
    select: selectActiveShares,
  });
  const links = query.data ?? [];

  const [pendingRevokeId, setPendingRevokeId] = useState<string | undefined>(undefined);
  const [revokingId, setRevokingId] = useState<string | undefined>(undefined);
  const [confirmRevokeAll, setConfirmRevokeAll] = useState(false);
  const [revokingAll, setRevokingAll] = useState(false);
  const [announcement, setAnnouncement] = useState('');

  const revoke = useMutation({
    mutationFn: (id: string) => revokeShare(id),
    onSettled: () => {
      setRevokingId(undefined);
      void client.invalidateQueries({ queryKey: SHARES_KEY });
    },
    onSuccess: () => {
      setAnnouncement(t('share.revoked.announcement'));
    },
  });

  const revokeAll = useMutation({
    mutationFn: async (ids: readonly string[]) => {
      const results = await Promise.allSettled(ids.map((id) => revokeShare(id)));
      const failed = results.filter((r) => r.status === 'rejected').length;
      if (failed > 0) throw new Error(`${String(failed)} link(s) could not be revoked`);
    },
    onSettled: () => {
      setRevokingAll(false);
      void client.invalidateQueries({ queryKey: SHARES_KEY });
    },
    onSuccess: () => {
      setAnnouncement(t('share.revoked.announcement'));
    },
  });

  function confirmSingleRevoke() {
    if (pendingRevokeId === undefined) return;
    const id = pendingRevokeId;
    setPendingRevokeId(undefined);
    setRevokingId(id);
    revoke.mutate(id);
  }

  function handleRevokeAllConfirmed() {
    setConfirmRevokeAll(false);
    setRevokingAll(true);
    revokeAll.mutate(links.map((link) => link.id));
  }

  const busy = revokingId !== undefined || revokingAll;

  return (
    <>
      <SettingsCard>
        {query.isLoading ? (
          <TextRow>
            <Spinner />
          </TextRow>
        ) : null}

        {query.isError ? (
          <Alert variant="destructive">
            <AlertDescription>
              {t('share.settings.loadError')}
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="mt-2 w-fit"
                onClick={() => void query.refetch()}
              >
                <RefreshCw aria-hidden="true" className="size-3.5" />
                {t('settings.actions.retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : null}

        {!query.isError && !query.isLoading && links.length === 0 ? (
          <TextRow>{t('share.settings.empty')}</TextRow>
        ) : null}

        {links.length > 0 ? (
          <ul className="divide-y divide-border">
            {links.map((link) => (
              <li key={link.id}>
                <ShareLinkRow
                  inCard
                  link={link}
                  revoking={revokingId === link.id || revokingAll}
                  onRevokeClick={setPendingRevokeId}
                />
              </li>
            ))}
          </ul>
        ) : null}
      </SettingsCard>

      {links.length > 0 ? (
        <SettingsCard>
          <PressRow
            label={t('share.settings.revokeAll')}
            tone="danger"
            busy={revokingAll}
            disabled={busy}
            onPress={() => {
              setConfirmRevokeAll(true);
            }}
          />
        </SettingsCard>
      ) : null}

      {revoke.isError || revokeAll.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{t('share.settings.revokeError')}</AlertDescription>
        </Alert>
      ) : null}

      <span role="status" className="sr-only">
        {announcement}
      </span>

      <RevokeConfirmDialog
        open={pendingRevokeId !== undefined}
        onConfirm={confirmSingleRevoke}
        onCancel={() => {
          setPendingRevokeId(undefined);
        }}
      />

      <ConfirmDialog
        open={confirmRevokeAll}
        onOpenChange={setConfirmRevokeAll}
        title={t('share.settings.revokeAllConfirm.title')}
        description={t('share.settings.revokeAllConfirm.body')}
        cancelLabel={t('share.modal.cancel')}
        confirmLabel={t('share.settings.revokeAllConfirm.confirm')}
        onConfirm={handleRevokeAllConfirmed}
      />
    </>
  );
}
