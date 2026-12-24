import { ShieldOff, X } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { useCapabilities } from '../admin/useAdmin';
import {
  inertGrantsNotice,
  useApprovalGrants,
  useRevokeApprovalGrant,
  type ApprovalGrant,
} from '../approvals/useApprovalGrants';
import { Spinner } from '../components/Spinner';
import { ActionRow, SettingsCard, TextRow } from './SettingsRows';
import { ToolPoliciesPanel } from './ToolPoliciesPanel';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { Button } from '@/components/ui/button';

// StandingApprovalsPanel is where an "Always approve" stops being permanent. The operator
// grants it in one click from an approval prompt, so revoking it must be one click too, on
// the surface they already use — a grant that can only be undone from a terminal is a
// one-way door with a hidden handle.
//
// It lists only the AUTHENTICATED principal's own grants: the server scopes the read, and
// there is no identity picker here on purpose. Deciding what ANOTHER identity may do is the
// capability admin's job; this one is the operator's own standing consent.
export function StandingApprovalsPanel() {
  const { t } = useTranslation();
  const grantsQuery = useApprovalGrants();
  const revoke = useRevokeApprovalGrant();
  const notice = inertGrantsNotice(useCapabilities());
  const grants = grantsQuery.data ?? [];

  return (
    <>
      {notice === undefined ? null : (
        <Alert role="status" className="border-warning bg-warning/10 text-warning">
          <ShieldOff aria-hidden="true" />
          <AlertDescription className="text-warning">{t(notice)}</AlertDescription>
        </Alert>
      )}

      <SettingsCard
        title={t('settings.permissions.standing')}
        hint={t('settings.standingApprovals.body')}
      >
        {grantsQuery.isPending ? (
          <TextRow>
            <Spinner />
          </TextRow>
        ) : null}

        {grantsQuery.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{t('settings.standingApprovals.error')}</AlertDescription>
          </Alert>
        ) : null}

        {revoke.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{t('settings.standingApprovals.revokeError')}</AlertDescription>
          </Alert>
        ) : null}

        {!grantsQuery.isPending && !grantsQuery.isError && grants.length === 0 ? (
          // An empty list is the safe state, not a missing feature: say what it means.
          <TextRow>{t('settings.standingApprovals.empty')}</TextRow>
        ) : null}

        {grants.length > 0 ? (
          <ul className="divide-y divide-border">
            {grants.map((grant) => (
              <GrantRow
                key={`${grant.tool} ${grant.action}`}
                grant={grant}
                busy={revoke.isPending}
                onRevoke={() => {
                  revoke.mutate({ tool: grant.tool, action: grant.action });
                }}
              />
            ))}
          </ul>
        ) : null}
      </SettingsCard>

      <ToolPoliciesPanel />
    </>
  );
}

interface GrantRowProps {
  readonly grant: ApprovalGrant;
  readonly busy: boolean;
  readonly onRevoke: () => void;
}

function GrantRow({ grant, busy, onRevoke }: GrantRowProps) {
  const { t } = useTranslation();
  return (
    <li>
      <ActionRow
        data
        label={grant.subject}
        hint={t('settings.standingApprovals.grantedAt', {
          date: new Date(grant.granted_at).toLocaleString(),
        })}
      >
        <Button type="button" variant="outline" size="sm" disabled={busy} onClick={onRevoke}>
          <X aria-hidden="true" />
          {t('settings.standingApprovals.revoke')}
        </Button>
      </ActionRow>
    </li>
  );
}
