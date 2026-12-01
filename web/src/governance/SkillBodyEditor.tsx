import { useTranslation } from 'react-i18next';
import { RichTextEditor } from '@/components/RichTextEditor';

// SkillBodyEditor — the rich-text surface for a skill body.
//
// A skill on disk is MARKDOWN, and the file is the contract with the loader and with
// whoever wrote it by hand. So the editor is deliberately constrained to what markdown can
// express — headings, emphasis, lists, code, quotes, links — and nothing else. No colour,
// no fonts, no exotic tables: anything the serializer cannot round-trip would be silently
// dropped on save, and an editor that quietly discards what you typed is worse than a
// textarea.
//
// The document is held as markdown in the parent's state, not as HTML. Tiptap owns the
// editing session only; every keystroke is serialized straight back to markdown, so what
// the operator sees, what gets POSTed, and what lands in SKILL.md are one string.

export interface SkillBodyEditorProps {
  /** The markdown body. Only the INITIAL value seeds the editor (RichTextEditor's sync note). */
  readonly value: string;
  readonly onChange: (markdown: string) => void;
  readonly label: string;
}

export function SkillBodyEditor({ value, onChange, label }: SkillBodyEditorProps) {
  const { t } = useTranslation();

  return (
    <div className="flex min-w-0 flex-col">
      <RichTextEditor
        format="markdown"
        value={value}
        onChange={onChange}
        label={label}
        contentClassName="min-h-[18rem] max-w-[70ch] px-6 py-5"
      />
      <p className="px-6 pb-3 font-mono text-[11px] tracking-[0.04em] text-text-muted">
        {t('governance.skills.editor.markdownHint')}
      </p>
    </div>
  );
}
