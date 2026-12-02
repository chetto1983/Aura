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
    '✓ web_fetch (domains: go.dev, ansa.it); ✓ calendar__send_email (recipients: a@x.it, b@y.it); ⚠ shell_exec; ⚠ notes add',
  open: 'shell_exec',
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
  it('shows the goal, cadence, first run and one row per subject with its mark and bindings', async () => {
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
    const [fetch, mail, shell, notes] = rows as [
      HTMLElement,
      HTMLElement,
      HTMLElement,
      HTMLElement,
    ];
    expect(within(fetch).getByText('provato')).toBeTruthy();
    expect(within(fetch).getByText('web_fetch')).toBeTruthy();
    expect(within(fetch).getByText('go.dev')).toBeTruthy();
    expect(within(fetch).getByText('ansa.it')).toBeTruthy();
    expect(within(fetch).getByText('domini:')).toBeTruthy();
    expect(within(mail).getByText('a@x.it')).toBeTruthy();
    expect(within(mail).getByText('b@y.it')).toBeTruthy();
    expect(within(mail).getByText('destinatari:')).toBeTruthy();
    expect(within(shell).getByText('non provato')).toBeTruthy();
    expect(within(shell).queryByText('destinatari:')).toBeNull();
    expect(within(notes).getByText('notes add')).toBeTruthy();

    // The approval's own controls are InlineApprovalCard's, unchanged.
    expect(screen.getByRole('button', { name: 'Rifiuta' })).toBeTruthy();
    expect(card.querySelector('[aria-invalid]')).toBeNull();
  });

  it('warns about open egress only when a subject can send data to any site', () => {
    const { unmount } = renderCard(consentApproval());
    const note = screen.getByRole('note');
    expect(note.textContent).toBe('Can send data to any site: shell_exec');
    unmount();

    renderCard(
      consentApproval({ ...PARAMS, tools: '✓ web_fetch (domains: go.dev)', open: 'none' }),
    );
    expect(screen.queryByRole('note')).toBeNull();
  });

  it('shows a subject declared for any site as qualunque sito, on the open-egress line', async () => {
    await i18n.changeLanguage('it');
    renderCard(
      consentApproval({
        ...PARAMS,
        tools: '✓ web_fetch (any site); ⚠ shell_exec',
        open: 'web_fetch, shell_exec',
      }),
    );
    const card = screen.getByRole('region', { name: 'Attività pianificata' });
    const [fetch] = within(card).getAllByRole('listitem') as [HTMLElement, HTMLElement];
    expect(within(fetch).getByText('web_fetch')).toBeTruthy();
    expect(within(fetch).getByText('qualunque sito')).toBeTruthy();
    expect(within(fetch).queryByText('*')).toBeNull();
    expect(within(fetch).queryByText('any site')).toBeNull();
    expect(screen.getByRole('note').textContent).toBe(
      'Può inviare dati a qualunque sito: web_fetch, shell_exec',
    );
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
      { ...PARAMS, tools: 'web_fetch (domains: go.dev)' },
      { ...PARAMS, tools: '✓ web_fetch (domains: go.dev' },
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
  it('reads subjects, bindings and open egress as the server writes them', () => {
    const consent = parseScheduledConsent({ key: 'approval.scheduled.consent', params: PARAMS });
    expect(consent?.subjects).toEqual([
      {
        tried: true,
        label: 'web_fetch',
        recipients: [],
        domains: ['go.dev', 'ansa.it'],
        anySite: false,
      },
      {
        tried: true,
        label: 'calendar__send_email',
        recipients: ['a@x.it', 'b@y.it'],
        domains: [],
        anySite: false,
      },
      { tried: false, label: 'shell_exec', recipients: [], domains: [], anySite: false },
      { tried: false, label: 'notes add', recipients: [], domains: [], anySite: false },
    ]);
    const anySite = parseScheduledConsent({
      key: 'approval.scheduled.consent',
      params: { ...PARAMS, tools: '⚠ web_fetch (any site)', open: 'web_fetch' },
    });
    expect(anySite?.subjects).toEqual([
      { tried: false, label: 'web_fetch', recipients: [], domains: [], anySite: true },
    ]);
    expect(consent?.open).toEqual(['shell_exec']);
    expect(parseScheduledConsent(undefined)).toBeNull();
    expect(parseScheduledConsent({ key: 'approval.task.cancel', params: PARAMS })).toBeNull();
  });
});
