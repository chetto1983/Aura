import { useTranslation } from 'react-i18next';
import type { BudgetLimit } from './sseAdapter_delta';

// BudgetLimitNotice — the visible half of a budget trip (amendment #188). The agent
// has always ended a cut-off turn with limit_hit/steps_consumed on the wire; the
// cockpit rendered the synthesized answer and nothing else, so an operator could not
// tell a turn that finished from one that was stopped at 25 steps. Read off the
// assistant message's metadata (budgetLimit.ts) — a status line under the answer,
// never a message part the runtime could branch from.

export function BudgetLimitNotice({
  limit,
  isAdmin,
}: {
  readonly limit: BudgetLimit | undefined;
  /** An administrator has the limit in Settings, and is told where. */
  readonly isAdmin: boolean;
}) {
  const { t } = useTranslation();
  if (limit === undefined) return null;
  const cap =
    limit.reason === 'max_steps'
      ? 'maxSteps'
      : limit.reason === 'wallclock'
        ? 'wallclock'
        : 'other';
  const key =
    `chat.budget.${isAdmin || cap === 'other' ? cap : (`${cap}Member` as const)}` as const;
  return (
    <p
      role="status"
      data-budget-limit={limit.reason}
      className="rounded-md border border-warning/60 bg-warning/10 px-3 py-2 text-[0.8rem] leading-snug text-warning"
    >
      {t(key, { steps: limit.stepsConsumed, reason: limit.reason })}
    </p>
  );
}
