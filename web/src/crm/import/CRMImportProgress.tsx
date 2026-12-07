import { useTranslation } from 'react-i18next';
import type { ImportProgress } from './importRunner';
import { Button } from '@/components/ui/button';
import { DialogFooter } from '@/components/ui/dialog';

/** The rows going, with the CRM's waits, and the button that stops before the next row. */
export function CRMImportProgress({
  progress,
  onStop,
}: {
  readonly progress: ImportProgress;
  readonly onStop: () => void;
}) {
  const { t } = useTranslation();
  const running = t('crm.import.running', { done: progress.done, total: progress.total });
  return (
    <div className="flex flex-col gap-3">
      <progress
        className="h-2 w-full"
        max={progress.total}
        value={progress.done}
        aria-label={running}
      />
      <p role="status" className="text-sm text-text">
        {running}
        {progress.waiting > 0 && ` · ${t('crm.import.waiting', { seconds: progress.waiting })}`}
      </p>
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onStop}>
          {t('crm.import.cancel')}
        </Button>
      </DialogFooter>
    </div>
  );
}
