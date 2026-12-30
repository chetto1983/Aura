import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { messageBudgetLimit } from '../budgetLimit';
import { BudgetLimitNotice } from '../BudgetLimitNotice';

describe('BudgetLimitNotice', () => {
  it('reads the trip off message metadata and rejects malformed shapes', () => {
    expect(
      messageBudgetLimit({
        id: 'm',
        role: 'assistant',
        content: [],
        metadata: { custom: { budgetLimit: { reason: 'max_steps', stepsConsumed: 25 } } },
      }),
    ).toEqual({ reason: 'max_steps', stepsConsumed: 25 });
    expect(messageBudgetLimit({ id: 'm', role: 'assistant', content: [] })).toBe(undefined);
    expect(
      messageBudgetLimit({
        id: 'm',
        role: 'assistant',
        content: [],
        metadata: { custom: { budgetLimit: { reason: '' } } },
      }),
    ).toBe(undefined);
  });

  it.each(['max_steps', 'wallclock'])(
    'sends a member to no limit they cannot change (%s)',
    (reason) => {
      render(<BudgetLimitNotice limit={{ reason, stepsConsumed: 25 }} isAdmin={false} />);
      const words = screen.getByRole('status').textContent;
      expect(words).toContain('25 steps');
      expect(words).toContain('Send "continue"');
      expect(words).not.toContain('Settings');
    },
  );

  it('names the cap that cut the turn and what to do next; renders nothing otherwise', () => {
    const { rerender } = render(
      <BudgetLimitNotice limit={{ reason: 'max_steps', stepsConsumed: 25 }} isAdmin />,
    );
    const status = screen.getByRole('status');
    expect(status.getAttribute('data-budget-limit')).toBe('max_steps');
    expect(status.textContent).toContain('step limit (25 steps)');
    expect(status.textContent).toContain('Send "continue"');
    expect(status.textContent).toContain('Settings, under Spending and limits');

    rerender(<BudgetLimitNotice limit={{ reason: 'wallclock', stepsConsumed: 9 }} isAdmin />);
    expect(screen.getByRole('status').textContent).toContain('time limit after 9 steps');

    rerender(<BudgetLimitNotice limit={{ reason: 'dedup', stepsConsumed: 3 }} isAdmin />);
    expect(screen.getByRole('status').textContent).toContain('(dedup) after 3 steps');

    rerender(<BudgetLimitNotice limit={undefined} isAdmin />);
    expect(screen.queryByRole('status')).toBeNull();
  });
});

describe('the stopped turn’s words', () => {
  it.each(['en', 'it'])('names the page and the controls an administrator has (%s)', (language) => {
    const t = i18n.getFixedT(language);
    expect(t('chat.budget.maxSteps')).toContain(t('settings.spending.steps'));
    expect(t('chat.budget.wallclock')).toContain(t('settings.spending.time'));
    for (const key of ['chat.budget.maxSteps', 'chat.budget.wallclock'])
      expect(t(key)).toContain(t('settings.pages.budget'));
  });
});
