import { fieldText, type CRMEntity, type CRMRecord, type CRMSchema } from './crmApi';

/**
 * Atomic CRM's export, over Relaticle's records: one row per record with its name, a person's
 * company, every schema field, and when it was added and last changed. Italian Excel splits a
 * line on `;`, so an Italian export uses it; the BOM makes Excel read the file as UTF-8.
 */

function cell(value: string, separator: string): string {
  // A leading = + - @ would run as a formula in a spreadsheet (CSV injection).
  const safe = /^[=+\-@\t\r]/.test(value) ? `'${value}` : value;
  return /["\n\r]/.test(safe) || safe.includes(separator) ? `"${safe.replace(/"/g, '""')}"` : safe;
}

export function crmCSV(
  entity: CRMEntity,
  records: readonly CRMRecord[],
  schema: CRMSchema | undefined,
  headers: {
    readonly name: string;
    readonly company: string;
    readonly created: string;
    readonly updated: string;
  },
  language: string,
): string {
  const separator = csvSeparator(language);
  const fields = Object.entries(schema?.custom_fields ?? {});
  const withCompany = entity !== 'companies';
  const head = [
    headers.name,
    ...(withCompany ? [headers.company] : []),
    ...fields.map(([, field]) => field.name),
    headers.created,
    headers.updated,
  ];
  const rows = records.map((record) => [
    record.attributes.name,
    ...(withCompany ? [record.company?.name ?? ''] : []),
    ...fields.map(([code]) => fieldText(record.attributes.custom_fields[code])),
    record.attributes.created_at,
    record.attributes.updated_at,
  ]);
  return csvText([head, ...rows], separator);
}

/** Lines as a CSV file Excel opens: the BOM, each cell quoted when it must be and defused when it
 * would run as a formula. */
export function csvText(lines: readonly (readonly string[])[], separator: string): string {
  return `﻿${lines.map((line) => line.map((value) => cell(value, separator)).join(separator)).join('\r\n')}\r\n`;
}

/** The separator an export in language uses: Italian Excel splits a line on `;`. */
export function csvSeparator(language: string): string {
  return language.startsWith('it') ? ';' : ',';
}

/** Hands the file to the browser as a download. */
export function downloadCSV(fileName: string, csv: string): void {
  const url = URL.createObjectURL(new Blob([csv], { type: 'text/csv;charset=utf-8' }));
  const link = document.createElement('a');
  link.href = url;
  link.download = fileName;
  link.click();
  URL.revokeObjectURL(url);
}
