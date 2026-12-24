import { useId } from 'react';
import { useTranslation } from 'react-i18next';
import { Download } from 'lucide-react';
import { CopyTextButton } from './CopyTextButton';
import { Button } from '@/components/ui/button';

const BACKUP_CODES_FILE = 'aura-backup-codes.txt';

/** The backup codes Authula returns once, with copy and a .txt download. */
export function BackupCodes({ codes }: { readonly codes: readonly string[] }) {
  const { t } = useTranslation();
  const titleId = useId();

  // The file is built in the page and handed to the browser's download: the codes never go
  // through a server again.
  function download() {
    const body = `${t('settings.security.totp.backup.fileHeader')}\n\n${codes.join('\n')}\n`;
    const url = URL.createObjectURL(new Blob([body], { type: 'text/plain' }));
    const link = document.createElement('a');
    link.href = url;
    link.download = BACKUP_CODES_FILE;
    link.click();
    // Revoking in the same tick can cancel the download the click just started in some browsers.
    setTimeout(() => {
      URL.revokeObjectURL(url);
    });
  }

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-1">
        <h3 id={titleId} className="text-[1.0325rem] font-semibold text-text">
          {t('settings.security.totp.backup.title')}
        </h3>
        <p className="text-[0.9rem] text-text-muted">{t('settings.security.totp.backup.help')}</p>
      </div>
      <ul
        aria-labelledby={titleId}
        className="grid grid-cols-2 gap-x-6 gap-y-1 rounded-md border border-border bg-surface-2 px-4 py-3 font-mono text-[0.9rem] text-text sm:w-fit"
      >
        {codes.map((code) => (
          <li key={code}>{code}</li>
        ))}
      </ul>
      <div className="flex flex-wrap gap-2">
        <CopyTextButton text={codes.join('\n')} label={t('settings.security.totp.backup.copy')} />
        <Button type="button" variant="outline" size="sm" onClick={download}>
          <Download aria-hidden="true" />
          {t('settings.security.totp.backup.download')}
        </Button>
      </div>
    </div>
  );
}
