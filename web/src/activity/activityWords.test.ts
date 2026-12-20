import { describe, expect, it } from 'vitest';
import i18n from '../i18n/i18n';
import type { ActivityRow } from './activityApi';
import { rowLine, rowTitle, rowTone } from './activityWords';

const t = i18n.getFixedT('it');

function run(over: Partial<ActivityRow>): ActivityRow {
  return {
    at: '2026-12-20T09:30:00Z',
    kind: 'run',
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
