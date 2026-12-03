import type { ApprovalPresentation } from './useApprovals';

export const SCHEDULED_CONSENT_KEY = 'approval.scheduled.consent';

/** One destructive subject of an agent_job's consent: what its runs may call, and whom it reaches. */
export interface ConsentSubject {
  /** The tool, followed by its action for a multiplexed tool. */
  readonly label: string;
  readonly recipients: readonly string[];
}

export interface ScheduledConsent {
  readonly goal: string;
  readonly schedule: string;
  readonly when: string;
  /** Empty when the task's runs take no destructive action (the card's tools line says none). */
  readonly subjects: readonly ConsentSubject[];
  /** The sha256 the card binds its accept to. */
  readonly digest: string;
}

// The tools line of a task whose runs take no destructive action (tools.noDestructiveTools).
const NO_DESTRUCTIVE_TOOLS = 'none';

// The marker that starts each subject on the card's tools line (tools.subjectMarker). A card
// parked before it, whose subjects start with a ✓ or ⚠ mark, does not parse.
const SUBJECT_MARKER = '- ';

// The recipients internal/approvaltext reads off the card (tools.subjectLine), the last
// parenthesis of the subject. A recipient holds no parenthesis (tools.declaredRecipients refuses
// one).
const RECIPIENTS = /^(.*) \(recipients: ([^()]+)\)$/;

function parseSubject(line: string): ConsentSubject | null {
  if (!line.startsWith(SUBJECT_MARKER)) return null;
  let rest = line.slice(SUBJECT_MARKER.length);
  let recipients: string[] = [];
  const recipientMatch = RECIPIENTS.exec(rest);
  if (recipientMatch) {
    rest = recipientMatch[1] ?? '';
    recipients = (recipientMatch[2] ?? '').split(', ');
  }
  if (rest === '' || /[()]/.test(rest)) return null;
  return { label: rest, recipients };
}

/**
 * parseScheduledConsent reads an agent_job's consent card back from the params the server
 * derived from its question (internal/approvaltext/presentation_plugin.go). Anything that is
 * not exactly that card is null, so the caller falls back to the canonical question text.
 */
export function parseScheduledConsent(
  presentation: ApprovalPresentation | undefined,
): ScheduledConsent | null {
  if (presentation?.key !== SCHEDULED_CONSENT_KEY) return null;
  const { goal, schedule, when, tools, digest } = presentation.params;
  if (
    goal === undefined ||
    schedule === undefined ||
    when === undefined ||
    tools === undefined ||
    digest === undefined
  ) {
    return null;
  }
  const subjects: ConsentSubject[] = [];
  if (tools !== NO_DESTRUCTIVE_TOOLS) {
    for (const line of tools.split('; ')) {
      const subject = parseSubject(line);
      if (subject === null) return null;
      subjects.push(subject);
    }
  }
  return { goal, schedule, when, subjects, digest };
}
