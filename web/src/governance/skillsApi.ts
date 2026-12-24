// The skills' data layer (/api/governance/skills*). A non-200, 401 included, throws.

import { getJSON, sendJSON } from '../api/json';

export const GOV_SKILLS_PATH = '/api/governance/skills';
export const GOV_SKILLS_AUDIT_PATH = '/api/governance/skills/audit';

/** One skills lifecycle row (GET /api/governance/skills?stage=…). There is NO
 * action/run field by construction — the row carries metadata, and the lifecycle
 * verbs live on the board (GOV-02). `always` marks a skill that enters the prompt
 * every turn; the server omits the key when false. */
export interface SkillRow {
  readonly name: string;
  readonly description: string;
  readonly type: string;
  readonly always?: boolean;
  readonly language?: string;
  readonly contentHash?: string;
  /** Whether this caller may change the skill: it lives under the root their writes land
   * in. A skill the deployment ships, or one another person shared with them, is listed
   * and runnable but NOT theirs to archive or delete — the board must not offer a verb the
   * server will refuse. Required, not optional, precisely because the dangerous default is
   * "absent reads as allowed": the server sends it on every row, false included. */
  readonly owned: boolean;
}

/** One append-only skills-audit ledger row (GET /api/governance/skills/audit).
 * Sensitive resume/session internals are not part of the board DTO. */
export interface AuditRow {
  readonly ID: string;
  readonly CreatedAt: string;
  readonly ActorID: string;
  readonly SkillName: string;
  readonly Action: string;
  readonly ContentHash: string;
  readonly ApprovalSource: string;
  readonly GateRecommended: boolean;
  readonly GateTaken: boolean;
  readonly BlocklistOverride: boolean;
}

/** The two lifecycle stages a skill can be in. Amendment #97 retired 'pending': a
 * written skill is live, so there is no longer a stage where a skill exists but does
 * not work. The server 400s the retired name rather than quietly answering. */
export type SkillStage = 'active' | 'archived';

/** GET /api/governance/skills?stage=… — the lifecycle list for one stage. Pending/archived
 * rows carry NO action field (GOV-02). */
export async function fetchSkills(stage: SkillStage): Promise<readonly SkillRow[]> {
  const body = await getJSON<{ skills?: readonly SkillRow[] }>(
    `${GOV_SKILLS_PATH}?stage=${encodeURIComponent(stage)}`,
  );
  return body.skills ?? [];
}

/** GET /api/governance/skills/{name}/body — the markdown body of ONE ACTIVE skill:
 * what it actually tells the agent to do. An archived or unknown name throws
 * `Error("HTTP 404")` — only the active set is readable. */
export async function fetchSkillBody(name: string): Promise<string> {
  const body = await getJSON<{ body?: string }>(
    `${GOV_SKILLS_PATH}/${encodeURIComponent(name)}/body`,
  );
  return body.body ?? '';
}

/** GET /api/governance/skills/audit — the append-only ledger, newest-first. */
export async function fetchSkillsAudit(): Promise<readonly AuditRow[]> {
  const body = await getJSON<{ rows?: readonly AuditRow[] }>(GOV_SKILLS_AUDIT_PATH);
  return body.rows ?? [];
}

// === Phase-29 skills write surface (SKW-01/02/03) ===
// The shapes mirror internal/agui/governance_write_seam.go (SkillsInstallInfo /
// SkillsCatalogResult / SkillsCheckItem). The current operator contract installs directly
// after the server-side validation/write-boundary checks; legacy risk/checklist fields may
// still ride the response, but the cockpit does not render an approval ceremony.

/** One validation-checklist item returned by the backend for legacy/audit context. */
export interface SkillsCheckItem {
  readonly label: string;
  readonly passed: boolean;
}

/** POST /api/governance/skills/install response — source/hash/preview/destination plus
 * direct activation status. */
export interface SkillsInstallInfo {
  readonly name: string;
  readonly source: string;
  readonly content_hash: string;
  readonly preview: string;
  readonly destination: string;
  readonly risk_tier: string;
  readonly status: string;
  readonly checklist: readonly SkillsCheckItem[];
}

/** One parsed skills.sh catalog hit. */
export interface SkillsCatalogHit {
  readonly source: string;
  readonly skill: string;
  readonly installs: string;
}

/** GET /api/governance/skills/catalog response. `enabled` reflects the server
 * AURA_SKILLS_EXTERNAL_DISCOVERY explicit deployment opt-out; `hits` is empty when
 * disabled OR when the search found nothing. */
export interface SkillsCatalogResult {
  readonly enabled: boolean;
  readonly query: string;
  readonly hits: readonly SkillsCatalogHit[];
}

/** POST /api/governance/skills/install — install and activate a validated skill. An
 * empty/invalid source throws `Error("HTTP 400")`. */
export function installSkill(source: string): Promise<SkillsInstallInfo> {
  return sendJSON<SkillsInstallInfo>('POST', `${GOV_SKILLS_PATH}/install`, { source });
}

/** GET /api/governance/skills/catalog?q= — the flag-gated external discovery search. */
export async function searchSkillCatalog(
  query: string,
  signal?: AbortSignal,
): Promise<SkillsCatalogResult> {
  return getJSON<SkillsCatalogResult>(
    `${GOV_SKILLS_PATH}/catalog?q=${encodeURIComponent(query)}`,
    signal,
  );
}

/** POST /api/governance/skills/{name}/restore — restore an archived skill. A name collision
 * with an active skill throws `Error("HTTP 409")` (the inline colliding-restore error). */
export async function restoreSkill(name: string): Promise<void> {
  await sendJSON<unknown>('POST', `${GOV_SKILLS_PATH}/${encodeURIComponent(name)}/restore`);
}

/** POST /api/governance/skills/{name}/archive — archive an active skill (reversible). */
export async function archiveSkill(name: string): Promise<void> {
  await sendJSON<unknown>('POST', `${GOV_SKILLS_PATH}/${encodeURIComponent(name)}/archive`);
}

/** The draft an operator is authoring in the editor. `always` puts the skill in the
 * prompt every turn; the type is instruction (a snippet needs a language and is
 * authored through `aura skills snippet`). */
export interface SkillDraft {
  readonly name: string;
  readonly description: string;
  readonly body: string;
  readonly always: boolean;
}

/** The write-boundary verdict for a draft. `field` anchors the message to an input
 * ('name' | 'body'); empty means show it at form level. */
export interface SkillValidation {
  readonly ok: boolean;
  readonly field?: string;
  readonly message?: string;
}

/** POST /api/governance/skills/validate — dry-run the write boundary. It writes nothing
 * and answers 200 even for a rejected draft: a half-typed skill is not a bad request. */
export function validateSkill(draft: SkillDraft): Promise<SkillValidation> {
  return sendJSON<SkillValidation>('POST', `${GOV_SKILLS_PATH}/validate`, draft);
}

/** POST /api/governance/skills — create a skill. It is live when this resolves. */
export function createSkill(draft: SkillDraft): Promise<{ status: string }> {
  return sendJSON<{ status: string }>('POST', GOV_SKILLS_PATH, draft);
}

/** PATCH /api/governance/skills/{name} — update a skill in place. */
export function updateSkill(draft: SkillDraft): Promise<{ status: string }> {
  return sendJSON<{ status: string }>(
    'PATCH',
    `${GOV_SKILLS_PATH}/${encodeURIComponent(draft.name)}`,
    draft,
  );
}

/** DELETE /api/governance/skills/{name} — remove the skill for good (204, no body).
 * Unlike archive this is irreversible, which is why the board puts it behind a
 * confirm dialog and never on the row. */
export async function deleteSkill(name: string): Promise<void> {
  await sendJSON<unknown>('DELETE', `${GOV_SKILLS_PATH}/${encodeURIComponent(name)}`);
}
