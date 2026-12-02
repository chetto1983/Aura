import type { ApprovalPresentation } from './useApprovals';

export const SCHEDULED_CONSENT_KEY = 'approval.scheduled.consent';

/** One subject of an agent_job's consent: what its runs may call, and whom or where it reaches. */
export interface ConsentSubject {
  /** True when the chat trial ran it (✓), false when not (⚠). */
  readonly tried: boolean;
  /** The tool, followed by its action for a multiplexed tool. */
  readonly label: string;
  readonly recipients: readonly string[];
  readonly domains: readonly string[];
  /** True when the task was declared for any site (tools.subjectLine writes "(any site)"). */
  readonly anySite: boolean;
}

export interface ScheduledConsent {
  readonly goal: string;
  readonly schedule: string;
  readonly when: string;
  readonly subjects: readonly ConsentSubject[];
  /** The subjects that can send data to any site; empty when the card says none. */
  readonly open: readonly string[];
  /** The sha256 the card binds its accept to. */
  readonly digest: string;
}

// The binding groups internal/approvaltext reads off the card (tools.subjectLine): recipients
// first, then domains or "(any site)", each the last parenthesis of what precedes it. A binding
// holds no parenthesis (tools.declaredSubjects and consent.RegistrableDomain refuse one).
const DOMAINS = /^(.*) \(domains: ([^()]+)\)$/;
const RECIPIENTS = /^(.*) \(recipients: ([^()]+)\)$/;
const ANY_SITE = ' (any site)';

function splitList(value: string): string[] {
  return value.split(', ');
}

function parseSubject(line: string): ConsentSubject | null {
  const tried = line.startsWith('✓ ') ? true : line.startsWith('⚠ ') ? false : null;
  if (tried === null) return null;
  let rest = line.slice(2);
  let domains: string[] = [];
  let recipients: string[] = [];
  const anySite = rest.endsWith(ANY_SITE);
  const domainMatch = DOMAINS.exec(rest);
  if (anySite) {
    rest = rest.slice(0, -ANY_SITE.length);
  } else if (domainMatch) {
    rest = domainMatch[1] ?? '';
    domains = splitList(domainMatch[2] ?? '');
  }
  const recipientMatch = RECIPIENTS.exec(rest);
  if (recipientMatch) {
    rest = recipientMatch[1] ?? '';
    recipients = splitList(recipientMatch[2] ?? '');
  }
  if (rest === '' || /[()]/.test(rest)) return null;
  return { tried, label: rest, recipients, domains, anySite };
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
  const { goal, schedule, when, tools, open, digest } = presentation.params;
  if (
    goal === undefined ||
    schedule === undefined ||
    when === undefined ||
    tools === undefined ||
    open === undefined ||
    digest === undefined
  ) {
    return null;
  }
  const subjects: ConsentSubject[] = [];
  for (const line of tools.split('; ')) {
    const subject = parseSubject(line);
    if (subject === null) return null;
    subjects.push(subject);
  }
  return { goal, schedule, when, subjects, open: open === 'none' ? [] : splitList(open), digest };
}
