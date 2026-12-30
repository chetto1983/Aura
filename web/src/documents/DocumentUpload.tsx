import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Plus, Upload } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { ariaKeys, useShortcuts } from '@/lib/shortcuts';
import { cn } from '@/lib/utils';

export function DocumentUpload({
  onFiles,
  round = false,
}: {
  readonly onFiles: (files: readonly File[]) => void;
  /** On a phone a round "+" that fits beside the search; its name stays. */
  readonly round?: boolean;
}) {
  const { t } = useTranslation();
  const label = t('documents.workspace.uploadShort');
  const input = useRef<HTMLInputElement>(null);
  useShortcuts('documents.list', { upload: () => input.current?.click() });
  return (
    <>
      <Button
        onClick={() => input.current?.click()}
        className={cn(
          'gap-2',
          round && 'max-md:size-11 max-md:shrink-0 max-md:rounded-full max-md:p-0',
        )}
        aria-keyshortcuts={ariaKeys('documents.list', 'upload')}
      >
        <Upload aria-hidden="true" className={cn('size-4', round && 'max-md:hidden')} />
        {round && <Plus aria-hidden="true" className="hidden size-5 max-md:block" />}
        <span className={cn(round && 'max-md:sr-only')}>{label}</span>
      </Button>
      <input
        ref={input}
        type="file"
        multiple
        hidden
        aria-hidden="true"
        tabIndex={-1}
        aria-label={label}
        onChange={(event) => {
          onFiles(Array.from(event.target.files ?? []));
          event.target.value = '';
        }}
      />
    </>
  );
}
