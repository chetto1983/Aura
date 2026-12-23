import type { ReactNode } from 'react';
import { render } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { MemoryRouter } from 'react-router';
import { vi } from 'vitest';
import { ActivityPanel } from '../activity/ActivityPanel';
import type { ActivityRow, ActivitySnapshot } from '../activity/activityApi';
import type { MailFollow } from '../activity/followsApi';
import type { ApprovalGrant } from '../approvals/useApprovalGrants';
import type { Approval } from '../approvals/useApprovals';
import type { MessageDraft } from '../approvals/useThreadMessageDrafts';
import type { SchedulerTask } from '../governance/governanceApi';

// A fake of the Activity panel's endpoints at the fetch boundary (/api/activity, the grants list and
// its revoke, the pending approvals and drafts), so the panel's tests run through the real API
// modules and hooks.

export const TASK: SchedulerTask = {
  ID: 't1',
  Kind: 'reminder',
  ScheduleKind: 'cron',
  CronExpr: '30 9 * * *',
  EveryMinutes: 0,
  RunAt: '0001-01-01T00:00:00Z',
  TZ: 'Europe/Rome',
  StepBudget: 0,
  Status: 'active',
  NextRunAt: '2026-12-21T08:30:00Z',
  NotifyRoute: 'stdout',
  CreatedAt: '2026-12-01T00:00:00Z',
  UpdatedAt: '2026-12-01T00:00:00Z',
  Payload: { title: 'Pillola' },
  ConsecutiveFailures: 0,
};

export const TODAY_ROWS: readonly ActivityRow[] = [
  {
    at: '2026-12-20T08:00:00Z',
    kind: 'run',
    id: 'run-1',
    taskKind: 'agent_job',
    taskPayload: { title: 'Rassegna' },
    status: 'completed',
    summary: 'Tre notizie',
    attempts: 1,
    conversationId: 'conv-1',
  },
  {
    at: '2026-12-20T07:00:00Z',
    kind: 'run',
    id: 'run-2',
    taskKind: 'agent_job',
    taskPayload: { title: 'Senza chat' },
    status: 'completed',
    summary: 'Fatto',
    attempts: 1,
  },
];

export const APPROVAL: ActivityRow = {
  at: '2026-12-20T09:00:00Z',
  kind: 'approval',
  id: 'ap-1',
  status: 'done',
  scope: 'always',
  brief: '(args: to: ••••, body: ciao)',
  toolName: 'mail__send_message',
  title: 'Send a message',
  recipients: 'me@example.com',
  conversationId: 'conv-9',
};

/** Today with TODAY_ROWS and the given approvals, yesterday empty. */
export function snapshot(
  over: Partial<ActivitySnapshot> = {},
  { omitted = 0, approvals = [] as readonly ActivityRow[], approvalsOmitted = 0 } = {},
): ActivitySnapshot {
  return {
    timeZone: 'Europe/Rome',
    upcoming: [TASK],
    days: [
      { date: '2026-12-20', rows: TODAY_ROWS, omitted, approvals, approvalsOmitted },
      { date: '2026-12-19', rows: [], omitted: 0, approvals: [], approvalsOmitted: 0 },
    ],
    ...over,
  };
}

export const FOLLOW: MailFollow = {
  id: 42,
  state: 'open',
  counterpart: 'Marco Rossi',
  subject: 'Offerta',
  deadline: '2026-12-25T23:30:00Z',
  changed_at: '2026-12-22T10:00:00Z',
  conversation_id: 'conv-a',
};

export const GRANT: ApprovalGrant = {
  tool: 'mail_send',
  action: 'send',
  subject: 'mail_send send',
  title: 'Send a message',
  granted_at: '2026-12-20T08:00:00Z',
};

function json(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  });
}

export function urlOf(input: RequestInfo | URL): string {
  return typeof input === 'string' ? input : input instanceof URL ? input.href : input.url;
}

/**
 * Answers the panel's endpoints: the activity snapshot, the grants list (with grantsStatus) and its
 * revoke (with revokeStatus once `revoked` settles), the pending approvals and drafts, and the mail
 * follow-ups. An answer (with answerStatus once `answered` settles) takes its row off the list, as
 * one that applied or one another surface had moved leaves it.
 */
export function serve(
  body: ActivitySnapshot,
  {
    grants = [],
    grantsStatus = 200,
    revokeStatus = 200,
    revoked = Promise.resolve(),
    approvals = [],
    approvalsStatus = 200,
    drafts = [],
    draftsStatus = 200,
    follows = [],
    followsStatus = 200,
    answerStatus = 200,
    answered = Promise.resolve(),
  }: {
    grants?: ApprovalGrant[];
    grantsStatus?: number;
    revokeStatus?: number;
    revoked?: Promise<void>;
    approvals?: Approval[];
    approvalsStatus?: number;
    drafts?: MessageDraft[];
    draftsStatus?: number;
    follows?: MailFollow[];
    followsStatus?: number;
    answerStatus?: number;
    answered?: Promise<void>;
  } = {},
) {
  let followRows = follows;
  const fetchMock = vi.fn((input: RequestInfo | URL, _init?: RequestInit) => {
    const url = urlOf(input);
    if (url.endsWith('/api/approvals/grants/revoke')) {
      return revoked.then(() => json({ revoked: true }, revokeStatus));
    }
    if (url.endsWith('/api/approvals/grants')) return Promise.resolve(json(grants, grantsStatus));
    if (url.endsWith('/api/approvals')) return Promise.resolve(json(approvals, approvalsStatus));
    if (url.endsWith('/api/message-drafts/pending')) {
      return Promise.resolve(json(drafts, draftsStatus));
    }
    if (url.endsWith('/api/mail-follows')) {
      return Promise.resolve(json(followRows, followsStatus));
    }
    const answer = /\/api\/mail-follows\/(\d+)\/answer$/.exec(url);
    if (answer !== null) {
      return answered.then(() => {
        if (answerStatus === 200 || answerStatus === 409) {
          followRows = followRows.filter((row) => String(row.id) !== answer[1]);
        }
        return json(answerStatus === 200 ? {} : { error: 'Non più disponibile' }, answerStatus);
      });
    }
    return Promise.resolve(json(body));
  });
  vi.stubGlobal('fetch', fetchMock);
  return fetchMock;
}

export function renderPanel(
  onOpenBoard = vi.fn(),
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
  phone?: { readonly footer: ReactNode },
) {
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ActivityPanel
          onClose={vi.fn()}
          onOpenBoard={onOpenBoard}
          {...(phone === undefined ? {} : { phone })}
        />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return onOpenBoard;
}
