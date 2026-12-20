import { describe, expect, it } from 'vitest';
import type { ApprovalGrant } from '../approvals/useApprovalGrants';
import i18n from '../i18n/i18n';
import type { ActivityRow } from './activityApi';
import { grantLine, grantTitle, rowLine, rowTitle, rowTone } from './activityWords';

const t = i18n.getFixedT('it');

function run(over: Partial<ActivityRow>): ActivityRow {
  return {
    at: '2026-12-20T09:30:00Z',
    kind: 'run',
    id: 'run-1',
    taskKind: 'agent_job',
    taskPayload: { title: 'Rassegna' },
    ...over,
  };
}

describe('activityWords', () => {
  it('shows a completed run as ok, named for its task, with its summary', () => {
    const row = run({ status: 'completed', summary: 'Tre notizie' });
    expect(rowTone(row)).toBe('ok');
    expect(rowTitle(row, t)).toBe('Rassegna');
    expect(rowLine(row, t)).toBe('Tre notizie');
  });

  it('shows a failed run with its last error and its attempts', () => {
    const row = run({ status: 'failed', lastError: 'timeout', attempts: 3 });
    expect(rowTone(row)).toBe('failed');
    expect(rowLine(row, t)).toBe('timeout · 3 tentativi');
  });

  it('leaves the attempts out of a failure that ran once', () => {
    expect(rowLine(run({ status: 'failed', lastError: 'timeout', attempts: 1 }), t)).toBe(
      'timeout',
    );
  });

  it('shows a run that is still going as neutral', () => {
    const row = run({ status: 'running' });
    expect(rowTone(row)).toBe('neutral');
    expect(rowLine(row, t)).toBe('In corso');
  });

  it('shows a run a restart cut short as failed', () => {
    const row = run({ status: 'unknown_recovery' });
    expect(rowTone(row)).toBe('failed');
    expect(rowLine(row, t)).toBe('Interrotta (riavvio)');
  });
});

function card(over: Partial<ActivityRow>): ActivityRow {
  return {
    at: '2026-12-20T09:30:00Z',
    kind: 'approval',
    id: 'ap1',
    brief: '(args: to: me@example.com)',
    toolName: 'mail__send_message',
    title: 'Send a message',
    recipients: 'me@example.com',
    ...over,
  };
}

// The amendment of 2026-12-20: the title is the tool's own words and whom it sent to; the outcome
// word leads the line; the brief, written for the model, is never the title.
describe('activityWords for a decided approval', () => {
  it.each([
    ['accepted', 'once', 'Approvata · solo questa volta'],
    ['done', 'session', 'Approvata · per questa conversazione'],
    ['done', 'always', 'Approvata · sempre'],
  ])('shows %s with scope %s as approved, with the scope word', (status, scope, line) => {
    const row = card({ status, scope });
    expect(rowTitle(row, t)).toBe('Send a message · a me@example.com');
    expect(rowLine(row, t)).toBe(line);
    expect(rowTone(row)).toBe('ok');
  });

  it('shows a call still running after its accept, with its scope', () => {
    const row = card({ status: 'running', scope: 'always' });
    expect(rowLine(row, t)).toBe('Approvata · sempre · in corso');
    expect(rowTone(row)).toBe('neutral');
  });

  it.each(['not_run', 'unknown'])('shows an accepted call that ended %s as not run', (status) => {
    const row = card({ status, scope: 'once' });
    expect(rowLine(row, t)).toBe('Approvata · poi non eseguita');
    expect(rowTone(row)).toBe('failed');
  });

  // A new message closes a card nobody answered as not_run too (runner closeForMessage): it has no
  // scope, since only an accept records one, and it was never approved.
  it('never calls approved a card closed as not run before anyone answered it', () => {
    const row = card({ status: 'not_run' });
    expect(rowLine(row, t)).toBe('Scaduta · non eseguita');
    expect(rowTone(row)).toBe('neutral');
  });

  it('shows a declined card with its word alone', () => {
    const row = card({ status: 'declined' });
    expect(rowLine(row, t)).toBe('Rifiutata');
    expect(rowTone(row)).toBe('neutral');
  });

  it('shows an expired card as not run', () => {
    expect(rowLine(card({ status: 'expired' }), t)).toBe('Scaduta · non eseguita');
  });

  it('shows a cancelled request', () => {
    expect(rowLine(card({ status: 'cancelled' }), t)).toBe(
      'Annullata · la richiesta è stata annullata',
    );
  });

  // Ledger R4: a status the panel does not know never reads as approved.
  it.each([undefined, 'pending', 'something_new'])(
    'reads an unknown status %s as Scaduta',
    (status) => {
      const row = card(status === undefined ? {} : { status });
      expect(rowLine(row, t)).toBe('Scaduta · non eseguita');
      expect(rowTone(row)).toBe('neutral');
    },
  );

  it('names the tool when the server declares no title, and leaves out absent recipients', () => {
    expect(rowTitle(card({ status: 'declined', title: '', recipients: '' }), t)).toBe(
      'mail__send_message',
    );
    const { title: _title, recipients: _recipients, ...bare } = card({ status: 'declined' });
    expect(rowTitle(bare, t)).toBe('mail__send_message');
  });

  it('keeps a title in the server language and a masked recipient as recorded', () => {
    expect(rowTitle(card({ title: 'Invia un messaggio ✉', recipients: 'a@b.it, ••••' }), t)).toBe(
      'Invia un messaggio ✉ · a a@b.it, ••••',
    );
  });
});

function grant(over: Partial<ApprovalGrant>): ApprovalGrant {
  return {
    tool: 'mail__send_message',
    action: '',
    subject: 'mail__send_message',
    granted_at: '2026-12-20T08:00:00Z',
    ...over,
  };
}

describe('activityWords for a standing grant', () => {
  it('titles a grant by its card, else by its tool', () => {
    expect(grantTitle(grant({ title: 'Send a message' }))).toBe('Send a message');
    expect(grantTitle(grant({ title: '' }))).toBe('mail__send_message');
    expect(grantTitle(grant({}))).toBe('mail__send_message');
  });

  it('adds only the parts that say more than the tool name', () => {
    expect(grantLine(grant({}), '20 dic 2026', t)).toBe('sempre consentito · dal 20 dic 2026');
    expect(
      grantLine(
        grant({ tool: 'skill_manage', action: 'delete', subject: 'skill_manage delete' }),
        'x',
        t,
      ),
    ).toBe('delete · skill_manage delete · sempre consentito · dal x');
  });
});
