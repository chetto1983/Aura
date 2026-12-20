import { describe, expect, it } from 'vitest';
import i18n from '../i18n/i18n';
import type { ActivityRow } from './activityApi';
import { rowLine, rowTitle, rowTone } from './activityWords';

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
    brief: 'invio mail',
    toolName: 'mail_send',
    ...over,
  };
}

describe('activityWords for a decided approval', () => {
  it.each([
    ['accepted', 'once', 'solo questa volta'],
    ['done', 'session', 'per questa conversazione'],
    ['done', 'always', 'sempre'],
  ])('shows %s with scope %s as approved, with the scope word', (status, scope, line) => {
    const row = card({ status, scope });
    expect(rowTitle(row, t)).toBe('Approvata: invio mail');
    expect(rowLine(row, t)).toBe(line);
    expect(rowTone(row)).toBe('ok');
  });

  it('shows a call still running after its accept, with its scope', () => {
    const row = card({ status: 'running', scope: 'always' });
    expect(rowTitle(row, t)).toBe('Approvata: invio mail');
    expect(rowLine(row, t)).toBe('sempre · in corso');
    expect(rowTone(row)).toBe('neutral');
  });

  it.each(['not_run', 'unknown'])('shows an accepted call that ended %s as not run', (status) => {
    const row = card({ status, scope: 'once' });
    expect(rowTitle(row, t)).toBe('Approvata: invio mail');
    expect(rowLine(row, t)).toBe('poi non eseguita');
    expect(rowTone(row)).toBe('failed');
  });

  // A new message closes a card nobody answered as not_run too (runner closeForMessage): it has no
  // scope, since only an accept records one, and it was never approved.
  it('never calls approved a card closed as not run before anyone answered it', () => {
    const row = card({ status: 'not_run' });
    expect(rowTitle(row, t)).toBe('Scaduta: invio mail');
    expect(rowLine(row, t)).toBe('non eseguita');
    expect(rowTone(row)).toBe('neutral');
  });

  it('shows a declined card with no line', () => {
    const row = card({ status: 'declined' });
    expect(rowTitle(row, t)).toBe('Rifiutata: invio mail');
    expect(rowLine(row, t)).toBe('');
    expect(rowTone(row)).toBe('neutral');
  });

  it('shows an expired card as not run', () => {
    const row = card({ status: 'expired' });
    expect(rowTitle(row, t)).toBe('Scaduta: invio mail');
    expect(rowLine(row, t)).toBe('non eseguita');
  });

  it('shows a cancelled request', () => {
    const row = card({ status: 'cancelled' });
    expect(rowTitle(row, t)).toBe('Annullata: invio mail');
    expect(rowLine(row, t)).toBe('la richiesta è stata annullata');
  });

  it('names the tool when the card has no brief', () => {
    expect(rowTitle(card({ status: 'declined', brief: '' }), t)).toBe('Rifiutata: mail_send');
    const { brief: _brief, ...noBrief } = card({ status: 'declined' });
    expect(rowTitle(noBrief, t)).toBe('Rifiutata: mail_send');
  });
});
