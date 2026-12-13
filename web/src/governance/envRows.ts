import type { McpEnvChip } from './governanceApi';

// The env rows a server's credential forms edit. A stored secret row starts as the redacted
// ${KEY} placeholder, never the value; submitting the placeholder unchanged makes the backend's
// four-state merge keep the stored secret (SetServerEnv).

export interface EnvRow {
  readonly key: string;
  readonly secret: boolean;
  readonly required: boolean;
  readonly present: boolean;
  value: string;
}

export function placeholderToken(key: string): string {
  return `\${${key}}`;
}

export function initialRows(
  envKeys: readonly McpEnvChip[],
  requiredEnv: readonly string[],
): EnvRow[] {
  const required = new Set(requiredEnv);
  const present = envKeys.map<EnvRow>((chip) => ({
    key: chip.key,
    secret: chip.redacted,
    required: required.has(chip.key),
    present: true,
    value: chip.redacted ? placeholderToken(chip.key) : '',
  }));
  const missing = requiredEnv
    .filter((key) => !envKeys.some((chip) => chip.key === key))
    .map<EnvRow>((key) => ({ key, secret: true, required: true, present: false, value: '' }));
  return [...present, ...missing];
}

export function newRow(key: string): EnvRow {
  return { key, secret: true, required: false, present: false, value: '' };
}

/** A row the server does not have yet and the operator left empty is not submitted. */
export function submittedEnv(rows: readonly EnvRow[]): string[] {
  return rows
    .filter((row) => row.present || row.value !== '')
    .map((row) => `${row.key}=${row.value}`);
}

export function preservedSecret(rows: readonly EnvRow[]): boolean {
  return rows.some((row) => row.secret && row.present && row.value === placeholderToken(row.key));
}
