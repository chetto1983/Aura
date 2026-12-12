import cronstrue from 'cronstrue';
import 'cronstrue/locales/it';
import type { TFunction } from 'i18next';

// The task tool writes a schedule as `once`, `every <n>m` or `cron "<expr>"` (approvalSchedule in
// internal/agent/tools/task_consent_card.go). The card reads it in the operator's language; a cron
// also keeps its expression, so the words can be checked against what will run.

export interface Cadence {
  readonly text: string;
  /** The cron expression the words describe, when the schedule is a cron. */
  readonly expr?: string;
}

const CRON = /^cron "(.+)"$/;
const EVERY = /^every (\d+)m$/;

/** A cron expression in words, or null when it is not one cronstrue can read. */
export function cronWords(expr: string, language: string): string | null {
  try {
    const locale = language.startsWith('it') ? 'it' : 'en';
    return cronstrue.toString(expr, { locale, use24HourTimeFormat: true, verbose: true });
  } catch {
    return null;
  }
}

export function cadenceText(schedule: string, language: string, t: TFunction): Cadence {
  if (schedule === 'once') return { text: t('approval.question.once') };
  const every = EVERY.exec(schedule);
  if (every) {
    return {
      text: t('approval.question.scheduledConsent.everyMinutes', { count: Number(every[1]) }),
    };
  }
  const expr = CRON.exec(schedule)?.[1];
  if (expr === undefined) return { text: schedule };
  const text = cronWords(expr, language);
  return text === null ? { text: schedule } : { text, expr };
}
