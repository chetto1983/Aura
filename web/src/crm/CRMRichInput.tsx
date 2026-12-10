import { useRef, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { Paperclip } from 'lucide-react';
import { useTranslation } from 'react-i18next';
import { uploadCRMFile } from './crmApi';
import { withFileLinked } from './crmMedia';
import { crmErrorText } from './crmModel';
import { CRMRichText } from './CRMRichText';
import { RichTextEditor } from '@/components/RichTextEditor';
import { WarningNote } from '@/components/WarningNote';
import { Button } from '@/components/ui/button';
import { HttpError } from '@/api/json';

/** How the form and its files wait on each other: no save while a file is on its way, since the
 * link lands only when the upload ends, and no new file once the save has started. */
export interface CRMAttaching {
  readonly saving: boolean;
  readonly onUploading: (uploading: boolean) => void;
}

/** Relaticle's own limit (UploadAllowlist::maxBytes): a larger file is not sent at all. */
const FILE_MAX_BYTES = 10 << 20;

/** A rich text field of the form. A text holding what the editor would drop is shown, never
 * edited. Any other text takes a file: it goes to the CRM, its link is added at the end, and the
 * CRM ties the file to the record when the text is saved. */
export function CRMRichInput({
  id,
  label,
  locked,
  value,
  onChange,
  attaching,
}: {
  readonly id: string;
  readonly label: string;
  readonly locked: boolean;
  readonly value: string;
  readonly onChange: (value: string) => void;
  readonly attaching: CRMAttaching;
}) {
  const { t } = useTranslation();
  // The editor reads its value once: a file added from outside it opens a fresh one.
  const [seed, setSeed] = useState(0);
  if (locked) {
    return (
      <div id={id} className="flex flex-col gap-1.5">
        <WarningNote>{t('crm.form.richLocked')}</WarningNote>
        <div className="rounded-md border border-border px-3 py-2">
          <CRMRichText value={value} label={label} className="text-sm" />
        </div>
      </div>
    );
  }
  return (
    <div id={id} className="flex flex-col gap-1.5">
      <div className="overflow-hidden rounded-md border border-border">
        <RichTextEditor
          key={seed}
          format="html"
          value={value}
          onChange={onChange}
          label={label}
          contentClassName="min-h-24 px-3 py-2 [&_a]:text-text [&_a]:underline"
        />
      </div>
      <AttachFile
        attaching={attaching}
        onAttached={(file) => {
          onChange(withFileLinked(value, file));
          setSeed((n) => n + 1);
        }}
      />
    </div>
  );
}

function AttachFile({
  attaching,
  onAttached,
}: {
  readonly attaching: CRMAttaching;
  readonly onAttached: (file: { readonly name: string; readonly url: string }) => void;
}) {
  const { t } = useTranslation();
  const picker = useRef<HTMLInputElement>(null);
  const upload = useMutation({
    mutationFn: async (file: File) => {
      if (file.size > FILE_MAX_BYTES) throw new HttpError(413, 'crm_file_too_large');
      return uploadCRMFile(file);
    },
    onMutate: () => {
      attaching.onUploading(true);
    },
    onSuccess: onAttached,
    onSettled: () => {
      attaching.onUploading(false);
    },
  });
  const failed = upload.error;
  return (
    <div className="flex flex-col items-start gap-1">
      <input
        ref={picker}
        type="file"
        className="hidden"
        data-testid="crm-attach-input"
        onChange={(event) => {
          const file = event.currentTarget.files?.[0];
          event.currentTarget.value = '';
          if (file !== undefined) upload.mutate(file);
        }}
      />
      <Button
        type="button"
        variant="ghost"
        size="sm"
        disabled={upload.isPending || attaching.saving}
        onClick={() => picker.current?.click()}
      >
        <Paperclip aria-hidden="true" />
        {upload.isPending
          ? t('crm.files.attaching', { name: upload.variables.name })
          : t('crm.files.attach')}
      </Button>
      {failed !== null && (
        <p role="alert" className="text-xs text-danger">
          {failed instanceof HttpError
            ? t(`crm.files.errors.${failed.reason}`, { defaultValue: crmErrorText(failed, t) })
            : crmErrorText(failed, t)}
        </p>
      )}
    </div>
  );
}
