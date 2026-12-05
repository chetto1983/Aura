import { act, render, screen } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';
import { CRMImportSummary } from './CRMImportSummary';
import type { ImportRow } from './csvImport';
import type { ImportResult } from './importRunner';
import i18n from '@/i18n/i18n';

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

const ROWS: readonly ImportRow[] = [
  { line: 2, cells: [], name: 'Ada', match: '', company: '', write: { name: 'Ada' }, problems: [] },
];

function stopped(code: string): ImportResult {
  return {
    outcomes: [{ line: 2, status: 'failed', code, message: 'Ada' }],
    cancelled: false,
    companiesCreated: 0,
  };
}

describe('CRMImportSummary', () => {
  it("tells a contact's namesake to add an email, a company's to add its website", () => {
    const { unmount } = render(
      <CRMImportSummary entity="people" result={stopped('crm_name_exists')} rows={ROWS} />,
    );
    expect(
      screen.getByText(
        'Ada: c\'è già un contatto chiamato "Ada": senza email non si distingue, aggiungila',
      ),
    ).toBeTruthy();
    unmount();
    render(<CRMImportSummary entity="companies" result={stopped('crm_name_unsure')} rows={ROWS} />);
    expect(
      screen.getByText(
        'Ada: troppe aziende contengono "Ada" per escludere lo stesso nome: aggiungi il sito',
      ),
    ).toBeTruthy();
  });
});
