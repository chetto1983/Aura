import { useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { Upload } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { ariaKeys, useShortcuts } from '@/lib/shortcuts';

export function DocumentUpload({
  onFiles,
}: {
  readonly onFiles: (files: readonly File[]) => void;
}) {
  const { t } = useTranslation();
  const label = t('documents.workspace.uploadShort');
  const input = useRef<HTMLInputElement>(null);
  useShortcuts('documents.list', { upload: () => input.current?.click() });
  return (
    <>
      <Button
        onClick={() => input.current?.click()}
        className="gap-2"
        aria-keyshortcuts={ariaKeys('documents.list', 'upload')}
      >
        <Upload aria-hidden="true" className="size-4" />
        {label}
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
