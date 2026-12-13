import type { McpEnvChip } from './governanceApi';

// The env rows a server's credential forms edit. The cockpit never receives a stored value: a
// stored secret row starts as the redacted ${KEY} placeholder, any other stored row starts empty,
// and either submits ${KEY} while untouched, which makes the backend's merge keep the stored value
// (SetServerEnv). An empty submission would store an empty value: on 2026-12-13 a header with no
// secret marker (X-Tenant-Id) was emptied by any later save.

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
    .map(
      (row) =>
        `${row.key}=${row.present && row.value === '' ? placeholderToken(row.key) : row.value}`,
    );
}

/** The hint under a stored row; a row typed in the form has nothing stored until the save. */
export function storedHintKey(row: EnvRow): string | null {
  if (!row.present) return null;
  return row.secret ? 'governance.mcp.env.secretHint' : 'governance.mcp.env.storedHint';
}

export function preservedSecret(rows: readonly EnvRow[]): boolean {
  return rows.some((row) => row.secret && row.present && row.value === placeholderToken(row.key));
}
