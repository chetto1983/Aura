import { afterEach, describe, expect, it } from 'vitest';
import type { ReactNode } from 'react';
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../../i18n/i18n';
import { InlineApprovalCard } from '../InlineApprovalCard';
import { parseScheduledConsent } from '../scheduledConsent';
import { cadenceText } from '../cadence';
import type { Approval } from '../useApprovals';

const PARAMS = {
  goal: '[aura-misura] summarise the week on go.dev and mail it to me',
  schedule: 'cron "30 7 * * *"',
  when: '02/12 07:30 (Europe/Rome)',
  tools:
    '- memory_forget; - calendar__send_email (recipients: a@x.it, b@y.it); - delete_email; - notes delete',
  digest: 'a'.repeat(64),
};

function consentApproval(params: Record<string, string> = PARAMS): Approval {
  return {
    token: 'tok-consent',
    conversation_id: 'conv-1',
    kind: 'approval',
    question: 'Canonical consent question',
    priority: 90,
    options: ['once'],
    presentation: { key: 'approval.scheduled.consent', params },
  };
}

function renderCard(approval: Approval) {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } });
  const Wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  );
  return render(<InlineApprovalCard approval={approval} />, { wrapper: Wrapper });
}

afterEach(async () => {
  // Unmount first: a language change re-renders a mounted card outside act.
  cleanup();
  await i18n.changeLanguage('en');
});

describe('ScheduledConsentCard', () => {
  it('shows the goal, cadence, first run and one row per subject with its bindings', async () => {
    await i18n.changeLanguage('it');
    renderCard(consentApproval());
    const card = screen.getByRole('region', { name: 'Attività pianificata' });
    expect(within(card).getByText(PARAMS.goal)).toBeTruthy();
    expect(within(card).getByText('Alle 07:30, ogni giorno')).toBeTruthy();
    expect(within(card).getByText('30 7 * * *')).toBeTruthy();
    expect(within(card).getByText(PARAMS.when)).toBeTruthy();
    expect(screen.queryByText('Canonical consent question')).toBeNull();

    const rows = within(card).getAllByRole('listitem');
    expect(rows).toHaveLength(4);
    const [forget, mail, remove, notes] = rows as [
      HTMLElement,
      HTMLElement,
      HTMLElement,
      HTMLElement,
    ];
    expect(within(forget).getByText('memory_forget')).toBeTruthy();
    expect(within(mail).getByText('a@x.it')).toBeTruthy();
    expect(within(mail).getByText('b@y.it')).toBeTruthy();
    expect(within(mail).getByText('destinatari:')).toBeTruthy();
    expect(within(remove).queryByText('destinatari:')).toBeNull();
    expect(within(notes).getByText('notes delete')).toBeTruthy();
    expect(
      within(card).getByText('Strumenti distruttivi che le sue esecuzioni possono usare'),
    ).toBeTruthy();

    // The approval's own controls are InlineApprovalCard's, unchanged.
    expect(screen.getByRole('button', { name: 'Rifiuta' })).toBeTruthy();
    expect(card.querySelector('[aria-invalid]')).toBeNull();
  });

  // The cockpit half of the Go test TestTheCardShowsNoMark, fed its literal: a send line has its
  // recipients and neither ✓ nor ⚠.
  it('TestTheCardShowsNoMark: shows each destructive subject with its recipients and no mark', async () => {
    await i18n.changeLanguage('it');
    renderCard(
      consentApproval({
        ...PARAMS,
        tools: '- calendar__send_email (recipients: davide@example.com); - notes add',
      }),
    );
    const card = screen.getByRole('region', { name: 'Attività pianificata' });
    const [send, notes] = within(card).getAllByRole('listitem') as [HTMLElement, HTMLElement];
    expect(within(send).getByText('calendar__send_email')).toBeTruthy();
    expect(within(send).getByText('davide@example.com')).toBeTruthy();
    expect(within(notes).getByText('notes add')).toBeTruthy();
    expect(card.textContent).not.toMatch(/[✓⚠]|provato/);
  });

  // The cockpit half of the Go test TestACardWithNothingDestructiveSaysSo, fed its literal.
  it('says so when the runs take no destructive action', async () => {
    await i18n.changeLanguage('it');
    renderCard(consentApproval({ ...PARAMS, tools: 'none' }));
    const card = screen.getByRole('region', { name: 'Attività pianificata' });
    expect(within(card).queryByRole('list')).toBeNull();
    expect(within(card).getByText('Le sue esecuzioni non usano azioni distruttive.')).toBeTruthy();
    expect(screen.queryByText('Canonical consent question')).toBeNull();
  });

  it('clamps a long goal and expands it on request', () => {
    const goal = 'Read the news. '.repeat(30);
    renderCard(consentApproval({ ...PARAMS, goal }));
    const toggle = screen.getByRole('button', { name: 'Show all' });
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    // It reads as the xs muted labels around it, not as the variant's 13px semibold button.
    expect(toggle.className).toContain('text-xs');
    expect(toggle.className).not.toContain('text-[13px]');
    expect(toggle.className).not.toContain('min-h-[44px]');
    const text = screen.getByText(goal.trim(), { exact: false });
    expect(text.className).toContain('line-clamp-3');
    fireEvent.click(toggle);
    expect(screen.getByRole('button', { name: 'Show less' }).getAttribute('aria-expanded')).toBe(
      'true',
    );
    expect(text.className).not.toContain('line-clamp-3');
  });

  it('shows a short goal whole, with no control', () => {
    renderCard(consentApproval());
    expect(screen.queryByRole('button', { name: 'Show all' })).toBeNull();
  });

  it('falls back to the canonical question when the card does not parse', () => {
    for (const params of [
      { ...PARAMS, tools: 'calendar__send_email (recipients: a@x.it)' },
      { ...PARAMS, tools: '- calendar__send_email (recipients: a@x.it' },
      // A card parked before the marks were dropped (spec 2026-12-01, amended 2026-12-03).
      { ...PARAMS, tools: '✓ memory_forget; ⚠ calendar__send_email (recipients: a@x.it)' },
      { ...PARAMS, tools: '' },
      { goal: 'g' },
    ]) {
      const { unmount } = renderCard(consentApproval(params));
      expect(screen.getByText('Canonical consent question')).toBeTruthy();
      expect(screen.queryByRole('region', { name: 'Scheduled task' })).toBeNull();
      unmount();
    }
  });
});

describe('cadenceText', () => {
  it('reads each schedule the task tool writes in the card language, keeping an unreadable one as written', () => {
    const t = i18n.getFixedT('en');
    expect(cadenceText('cron "0 21 * * 1-5"', 'en', t)).toEqual({
      text: 'At 21:00, Monday through Friday',
      expr: '0 21 * * 1-5',
    });
    expect(cadenceText('cron "0 21 * * *"', 'it', i18n.getFixedT('it'))).toEqual({
      text: 'Alle 21:00, ogni giorno',
      expr: '0 21 * * *',
    });
    expect(cadenceText('every 30m', 'en', t)).toEqual({ text: 'Every 30 minutes' });
    expect(cadenceText('every 1m', 'it', i18n.getFixedT('it'))).toEqual({ text: 'Ogni minuto' });
    expect(cadenceText('once', 'it', i18n.getFixedT('it'))).toEqual({ text: 'una volta' });
    expect(cadenceText('cron "not a cron"', 'en', t)).toEqual({ text: 'cron "not a cron"' });
  });
});

describe('parseScheduledConsent', () => {
  it('reads subjects and their recipients as the server writes them, and none as no subject', () => {
    const consent = parseScheduledConsent({ key: 'approval.scheduled.consent', params: PARAMS });
    expect(consent?.subjects).toEqual([
      { label: 'memory_forget', recipients: [] },
      { label: 'calendar__send_email', recipients: ['a@x.it', 'b@y.it'] },
      { label: 'delete_email', recipients: [] },
      { label: 'notes delete', recipients: [] },
    ]);
    const none = parseScheduledConsent({
      key: 'approval.scheduled.consent',
      params: { ...PARAMS, tools: 'none' },
    });
    expect(none?.subjects).toEqual([]);
    expect(parseScheduledConsent(undefined)).toBeNull();
    expect(parseScheduledConsent({ key: 'approval.task.cancel', params: PARAMS })).toBeNull();
  });
});
