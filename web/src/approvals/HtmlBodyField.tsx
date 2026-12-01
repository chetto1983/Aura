import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { SandboxedHtmlPreview } from './SandboxedHtmlPreview';
import { mailEditorDrops } from '@/components/mailHtml';
import { RichTextEditor } from '@/components/RichTextEditor';
import { WarningNote } from '@/components/WarningNote';
import { Button } from '@/components/ui/button';

// HtmlBodyField is a mail draft's HTML body: a faithful preview first, and on request the rich
// text editor. The editor calls onChange only for a real edit, so a draft the operator only
// looked at keeps its HTML byte for byte; one Tiptap has re-serialized does not, and when the
// draft holds what the editor cannot keep, the editor says so before the first edit.

export interface HtmlBodyFieldProps {
  readonly label: string;
  readonly value: string;
  readonly onChange: (html: string) => void;
}

export function HtmlBodyField({ label, value, onChange }: HtmlBodyFieldProps) {
  const { t } = useTranslation();
  const [editing, setEditing] = useState(false);
  // Read once, off the draft as it arrived: after an edit, value is the editor's own HTML.
  const [lossy] = useState(() => mailEditorDrops(value));

  return (
    <div className="space-y-1">
      <div className="flex items-center justify-between gap-2">
        <p className="text-[13px] font-semibold text-text">{label}</p>
        <Button
          type="button"
          variant="ghost"
          onClick={() => {
            setEditing((on) => !on);
          }}
          // The variant's 44px floor and 13px semibold would outsize the label beside it.
          className="h-auto min-h-0 px-1 py-0.5 text-xs font-normal text-text-muted hover:bg-transparent hover:text-text hover:underline"
        >
          {t(editing ? 'messageDraft.previewBody' : 'messageDraft.editBody')}
        </Button>
      </div>
      {editing ? (
        <>
          {lossy ? <WarningNote>{t('messageDraft.editDrops')}</WarningNote> : null}
          <div className="overflow-hidden rounded-md border border-border">
            <RichTextEditor
              format="html"
              value={value}
              onChange={onChange}
              label={label}
              contentClassName="min-h-40 px-3 py-2 [&_a]:text-text [&_a]:underline"
            />
          </div>
        </>
      ) : (
        <SandboxedHtmlPreview html={value} title={label} />
      )}
    </div>
  );
}
