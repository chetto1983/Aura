import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import { BackupCodes } from '../BackupCodes';

const CODES = ['aaaa-1111', 'bbbb-2222', 'cccc-3333'];

describe('BackupCodes', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });

  it('copies the codes one per line', async () => {
    const writeText = vi.fn(() => Promise.resolve());
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    render(<BackupCodes codes={CODES} />);

    fireEvent.click(
      screen.getByRole('button', { name: i18n.t('settings.security.totp.backup.copy') }),
    );

    expect(writeText).toHaveBeenCalledWith(CODES.join('\n'));
    expect(await screen.findByText(i18n.t('settings.security.totp.copied'))).toBeTruthy();
  });

  it('downloads the codes as aura-backup-codes.txt and releases the object URL', async () => {
    let blob: Blob | undefined;
    const createObjectURL = vi.fn((value: Blob) => {
      blob = value;
      return 'blob:backup-codes';
    });
    const revokeObjectURL = vi.fn();
    vi.stubGlobal('URL', Object.assign(URL, { createObjectURL, revokeObjectURL }));
    let downloaded = '';
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      downloaded = this.download;
    });
    render(<BackupCodes codes={CODES} />);

    fireEvent.click(
      screen.getByRole('button', { name: i18n.t('settings.security.totp.backup.download') }),
    );

    expect(downloaded).toBe('aura-backup-codes.txt');
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:backup-codes');
    const text = await blob?.text();
    for (const code of CODES) expect(text).toContain(code);
  });
});
