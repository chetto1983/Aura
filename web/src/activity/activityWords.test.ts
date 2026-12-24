import { describe, expect, it } from 'vitest';
import type { ApprovalGrant } from '../approvals/useApprovalGrants';
import i18n from '../i18n/i18n';
import type { ActivityRow } from './activityApi';
import {
  dayOf,
  grantLine,
  grantName,
  grantTitle,
  rowLine,
  rowTitle,
  rowTone,
} from './activityWords';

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
    ['done', 'once', 'Approvata · solo questa volta'],
    ['done', 'session', 'Approvata · per questa conversazione'],
    ['done', 'always', 'Approvata · sempre'],
  ])('shows %s with scope %s as approved, with the scope word', (status, scope, line) => {
    const row = card({ status, scope });
    expect(rowTitle(row, t)).toBe('Send a message · a me@example.com');
    expect(rowLine(row, t)).toBe(line);
    expect(rowTone(row)).toBe('ok');
  });

  it('shows an accepted call whose tool failed as not succeeded, in the failed tone', () => {
    const row = card({ status: 'done', scope: 'once', failed: true });
    expect(rowLine(row, t)).toBe('Approvata · solo questa volta · non riuscita');
    expect(rowTone(row)).toBe('failed');
    expect(rowLine(row, i18n.getFixedT('en'))).toBe('Approved · just this once · failed');
  });

  // Accepted is a decision: the call has not run, and may never.
  it.each(['it', 'en'])('says in %s that an accepted call has not run yet', (language) => {
    const words = i18n.getFixedT(language);
    const accepted = words('activity.approval.accepted');
    const mail = card({ status: 'accepted', scope: 'once' });
    expect(rowLine(mail, words)).toBe(`${accepted} · ${words('activity.approval.notSentYet')}`);
    const other = card({ status: 'accepted', scope: 'once', recipients: '' });
    expect(rowLine(other, words)).toBe(`${accepted} · ${words('activity.approval.notRunYet')}`);
    expect(rowTone(mail)).toBe('neutral');
  });

  it('never calls failed a card that did not run, whatever the wire says', () => {
    const row = card({ status: 'declined', failed: true });
    expect(rowLine(row, t)).toBe('Rifiutata');
    expect(rowTone(row)).toBe('neutral');
  });

  it('shows a call still running after its accept, with its scope', () => {
    const row = card({ status: 'running', scope: 'always' });
    expect(rowLine(row, t)).toBe('Approvata · sempre · in corso');
    expect(rowTone(row)).toBe('neutral');
  });

  it('shows an accepted call that never ran as not run', () => {
    const row = card({ status: 'not_run', scope: 'once' });
    expect(rowLine(row, t)).toBe('Approvata · poi non eseguita');
    expect(rowTone(row)).toBe('failed');
  });

  // A send cut short may have gone out: the panel says neither that it failed nor that it left.
  it('shows an accepted call nothing confirmed as an unknown outcome', () => {
    const row = card({ status: 'unknown', scope: 'once' });
    expect(rowLine(row, t)).toBe(
      'Approvata · solo questa volta · esito sconosciuto, potrebbe essere andata a buon fine',
    );
    expect(rowLine(row, i18n.getFixedT('en'))).toBe(
      'Approved · just this once · outcome unknown, it may have gone through',
    );
    expect(rowTone(row)).toBe('attention');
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

  // Ledger S2: the subject is the tool and the action joined, so it never says more than they do;
  // an action already in the tool's name or the card's title is not repeated.
  it('adds only the parts that say more than the tool name and the title', () => {
    expect(grantLine(grant({}), '20 dic 2026', t)).toBe('sempre consentito · dal 20 dic 2026');
    expect(
      grantLine(
        grant({ tool: 'skill_manage', action: 'delete', subject: 'skill_manage delete' }),
        'x',
        t,
      ),
    ).toBe('delete · sempre consentito · dal x');
    expect(
      grantLine(grant({ tool: 'mail_send', action: 'send', subject: 'mail_send send' }), 'x', t),
    ).toBe('sempre consentito · dal x');
    expect(
      grantLine(
        grant({ tool: 'mail', action: 'archive', subject: 'mail archive', title: 'Archive mail' }),
        'x',
        t,
      ),
    ).toBe('sempre consentito · dal x');
    expect(
      grantLine(grant({ tool: 'mail', action: '', subject: 'mail · all folders' }), 'x', t),
    ).toBe('mail · all folders · sempre consentito · dal x');
  });

  // Ledger T6: an action is left out only when it is a whole word of the tool or the title, not a
  // piece of one.
  it('keeps a short action that is only part of a word of the tool or the title', () => {
    expect(
      grantLine(grant({ tool: 'mail_send', action: 'a', subject: 'mail_send a' }), 'x', t),
    ).toBe('a · sempre consentito · dal x');
    expect(
      grantLine(
        grant({ tool: 'shell_exec', action: 'rm', subject: 'shell_exec rm', title: 'Confirm' }),
        'x',
        t,
      ),
    ).toBe('rm · sempre consentito · dal x');
    expect(
      grantLine(
        grant({ tool: 'shell', action: 'RM', subject: 'shell RM', title: 'Rm files' }),
        'x',
        t,
      ),
    ).toBe('sempre consentito · dal x');
  });

  // Re-review F: an action of several words is left out when they are whole words of the tool or
  // the title, one after the other.
  it('leaves out an action whose words run whole inside the tool or the title', () => {
    expect(
      grantLine(
        grant({ tool: 'mail__send_message', action: 'send_message', subject: 'x' }),
        'x',
        t,
      ),
    ).toBe('x · sempre consentito · dal x');
    expect(
      grantLine(
        grant({ tool: 'shell', action: 'rm -rf', subject: 'x', title: 'Run rm -rf build' }),
        'x',
        t,
      ),
    ).toBe('x · sempre consentito · dal x');
    expect(
      grantLine(grant({ tool: 'mail__send_message', action: 'send mail', subject: 'x' }), 'x', t),
    ).toBe('send mail · x · sempre consentito · dal x');
    expect(
      grantLine(grant({ tool: 'mail__send_message', action: 'end_mess', subject: 'x' }), 'x', t),
    ).toBe('end_mess · x · sempre consentito · dal x');
    expect(grantLine(grant({ tool: 'mail', action: '--', subject: 'x' }), 'x', t)).toBe(
      '-- · x · sempre consentito · dal x',
    );
  });

  // Ledger S3: two grants with one title get Revoca names that tell them apart.
  it('names a grant by its subject too when another grant shares its title', () => {
    const rm = grant({
      tool: 'shell_exec',
      action: 'rm -rf build',
      subject: 'shell_exec rm -rf build',
    });
    const mv = grant({ tool: 'shell_exec', action: 'mv a b', subject: 'shell_exec mv a b' });
    const mail = grant({ title: 'Send a message' });
    expect([rm, mv, mail].map((g, _i, all) => grantName(g, all))).toEqual([
      'shell_exec · rm -rf build',
      'shell_exec · mv a b',
      'Send a message',
    ]);
  });

  // Ledger T7: a shared title whose subject says nothing more falls back to the action, then the
  // tool, and never ends on a dangling separator.
  it('names a shared title by its action or its tool when its subject says nothing more', () => {
    const title = 'Send a message';
    const byAction = grant({ title, action: 'send', subject: '' });
    const byTool = grant({ title, tool: 'mail__send_message', subject: `${title} ` });
    const bare = grant({ title, tool: '', subject: '' });
    expect([byAction, byTool, bare].map((g, _i, all) => grantName(g, all))).toEqual([
      'Send a message · send',
      'Send a message · mail__send_message',
      'Send a message',
    ]);
  });
});

describe('activityWords for the mail alerts', () => {
  const clock = { timeZone: 'Europe/Rome', language: 'it', date: '2026-12-20' };
  const alert = (over: Partial<ActivityRow> = {}): ActivityRow => ({
    at: '2026-12-20T08:40:00Z',
    kind: 'mail_alert',
    id: 'mail-alert-7',
    from: 'ada@example.com',
    subject: 'Contratto',
    ...over,
  });
  const down = (over: Partial<ActivityRow> = {}): ActivityRow => ({
    at: '2026-12-20T08:40:00Z',
    kind: 'mail_alert_down',
    id: 'mail-alert-down',
    cause: 'mail',
    ...over,
  });

  it('shows an alerted mail as Avviso mail, sender — subject, in the attention tone', () => {
    const row = alert();
    expect(rowTitle(row, t)).toBe('Avviso mail');
    expect(rowLine(row, t, clock)).toBe('ada@example.com — Contratto');
    expect(rowTone(row)).toBe('attention');
  });

  it('adds that the person marked it not useful', () => {
    expect(rowLine(alert({ notUseful: true }), t, clock)).toBe(
      'ada@example.com — Contratto · segnato non utile',
    );
    expect(rowLine(alert({ notUseful: true }), i18n.getFixedT('en'), clock)).toBe(
      'ada@example.com — Contratto · marked not useful',
    );
  });

  it('leaves out a sender or a subject the ledger never read', () => {
    expect(rowLine(alert({ from: '', subject: 'Contratto' }), t, clock)).toBe('Contratto');
    const bare: ActivityRow = { at: '2026-12-20T08:40:00Z', kind: 'mail_alert', id: 'x' };
    expect(rowLine(bare, t, clock)).toBe('');
  });

  it.each([
    ['mail', 'Non riesco a leggere la posta dalle 09:40'],
    ['model', 'Non riesco a chiedere al modello dalle 09:40'],
    ['context', 'Non riesco a valutare la posta (contesto non disponibile) dalle 09:40'],
    [undefined, 'Gli avvisi di posta non funzionano dalle 09:40'],
    ['something_new', 'Gli avvisi di posta non funzionano dalle 09:40'],
  ])('says an outage with cause %s in the failed tone', (cause, line) => {
    const row: ActivityRow =
      cause === undefined
        ? { at: '2026-12-20T08:40:00Z', kind: 'mail_alert_down', id: 'mail-alert-down' }
        : down({ cause });
    expect(rowTitle(row, t)).toBe('Avviso mail');
    expect(rowLine(row, t, clock)).toBe(line);
    expect(rowTone(row)).toBe('failed');
  });

  it('says the outage in English', () => {
    expect(rowLine(down(), i18n.getFixedT('en'), { ...clock, language: 'en' })).toBe(
      "Can't read your mail since 09:40 AM",
    );
  });

  // Ledger U2: an outage older than the day it is shown under says its day, not only its hour.
  it('says the day of an outage that began before the day it is shown under', () => {
    const old = down({ at: '2026-12-17T08:40:00Z' });
    expect(rowLine(old, t, { ...clock, date: '2026-12-19' })).toBe(
      'Non riesco a leggere la posta dalle 17 dic, 09:40',
    );
    expect(rowLine(old, t, { ...clock, date: '2026-12-17' })).toBe(
      'Non riesco a leggere la posta dalle 09:40',
    );
    // 23:40 UTC on the 19th is already the 20th in Rome: the day is the person's own.
    expect(rowLine(down({ at: '2026-12-19T23:40:00Z' }), t, clock)).toBe(
      'Non riesco a leggere la posta dalle 00:40',
    );
  });
});

describe('dayOf', () => {
  it('says a day the way the notices do', () => {
    expect(dayOf('2026-12-26T09:00:00Z', 'Europe/Rome', 'it')).toBe('sab 26 dic');
    expect(dayOf('2025-12-26T09:00:00Z', 'Europe/Rome', 'it')).toBe('ven 26 dic');
    expect(dayOf('2025-12-26T09:00:00Z', 'Europe/Rome', 'en')).toBe('Fri 26 Dec');
  });

  it("takes the day in the person's zone, around midnight and the clock changes", () => {
    expect(dayOf('2026-12-25T23:30:00Z', 'Europe/Rome', 'it')).toBe('sab 26 dic');
    expect(dayOf('2026-12-25T23:30:00Z', 'UTC', 'it')).toBe('ven 25 dic');
    // Rome is two hours ahead after the spring change, one after the autumn one.
    expect(dayOf('2027-03-28T22:30:00Z', 'Europe/Rome', 'it')).toBe('lun 29 mar');
    expect(dayOf('2026-10-25T22:30:00Z', 'Europe/Rome', 'it')).toBe('dom 25 ott');
  });
});
