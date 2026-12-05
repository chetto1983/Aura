import { useEffect, type ReactNode } from 'react';
import { EditorContent, useEditor, type Editor } from '@tiptap/react';
import StarterKit from '@tiptap/starter-kit';
import { Markdown } from 'tiptap-markdown';
import { useTranslation } from 'react-i18next';
import { MAIL_HREF } from './mailHtml';
import { RichTextLinkButton } from './RichTextLinkButton';
import { Button } from '@/components/ui/button';
import { cn } from '@/lib/utils';

// RichTextEditor — the cockpit's one rich-text surface, on Tiptap. The value it holds and
// hands back is a string in the caller's format, never Tiptap's document:
//
// - 'markdown' (a skill body): constrained to what markdown can express, so nothing the
//   serializer would drop on save can be typed.
// - 'html' (a mail body): the formatting a mail client renders, after editorcn's
//   email-composer (MIT, rtecn.space): no headings, code, quotes, rules or strike, and
//   links to web and mail addresses only.
//
// Pasted or seeded HTML goes through ProseMirror's schema: a node or attribute the schema
// does not define (a script, an image, an event handler) is dropped, and the Link mark
// drops an href its isAllowedUri refuses when it parses one.

type RichTextFormat = 'markdown' | 'html';

interface Tool {
  readonly key: string;
  readonly glyph: ReactNode;
  readonly run: (editor: Editor) => boolean;
  readonly active: (editor: Editor) => boolean;
}

const BOLD: Tool = {
  key: 'bold',
  glyph: 'B',
  run: (editor) => editor.chain().focus().toggleBold().run(),
  active: (editor) => editor.isActive('bold'),
};
const ITALIC: Tool = {
  key: 'italic',
  glyph: 'I',
  run: (editor) => editor.chain().focus().toggleItalic().run(),
  active: (editor) => editor.isActive('italic'),
};
const BULLET_LIST: Tool = {
  key: 'bulletList',
  glyph: '•',
  run: (editor) => editor.chain().focus().toggleBulletList().run(),
  active: (editor) => editor.isActive('bulletList'),
};
const ORDERED_LIST: Tool = {
  key: 'orderedList',
  glyph: '1.',
  run: (editor) => editor.chain().focus().toggleOrderedList().run(),
  active: (editor) => editor.isActive('orderedList'),
};

/** The link control, which needs an address, not a toggle. */
const LINK = 'link';

const TOOLS: Record<RichTextFormat, readonly (Tool | typeof LINK)[]> = {
  markdown: [
    {
      key: 'h2',
      glyph: 'H2',
      run: (editor) => editor.chain().focus().toggleHeading({ level: 2 }).run(),
      active: (editor) => editor.isActive('heading', { level: 2 }),
    },
    BOLD,
    ITALIC,
    BULLET_LIST,
    ORDERED_LIST,
    {
      key: 'code',
      glyph: '</>',
      run: (editor) => editor.chain().focus().toggleCode().run(),
      active: (editor) => editor.isActive('code'),
    },
    {
      key: 'codeBlock',
      glyph: '{ }',
      run: (editor) => editor.chain().focus().toggleCodeBlock().run(),
      active: (editor) => editor.isActive('codeBlock'),
    },
    {
      key: 'blockquote',
      glyph: '❝',
      run: (editor) => editor.chain().focus().toggleBlockquote().run(),
      active: (editor) => editor.isActive('blockquote'),
    },
  ],
  html: [
    BOLD,
    ITALIC,
    {
      key: 'underline',
      glyph: <span className="underline">U</span>,
      run: (editor) => editor.chain().focus().toggleUnderline().run(),
      active: (editor) => editor.isActive('underline'),
    },
    LINK,
    BULLET_LIST,
    ORDERED_LIST,
  ],
};

// A read-only view takes no trailing empty paragraph: it is there for the cursor, and it would
// show as a blank line under a document that ends on a list.
function extensions(format: RichTextFormat, readOnly: boolean) {
  if (format === 'markdown') {
    return [
      // The heading levels a SKILL.md actually uses; h1 is the skill's own title, which
      // the frontmatter already owns.
      StarterKit.configure({ heading: { levels: [2, 3] } }),
      Markdown.configure({ html: false, breaks: false, transformPastedText: true }),
    ];
  }
  // mailHtml.ts mirrors this set to warn before an edit drops what it cannot keep: change both.
  return [
    StarterKit.configure({
      blockquote: false,
      code: false,
      codeBlock: false,
      heading: false,
      horizontalRule: false,
      strike: false,
      ...(readOnly ? { trailingNode: false as const } : {}),
      link: {
        openOnClick: false,
        defaultProtocol: 'https',
        isAllowedUri: (url, { defaultValidate }) => defaultValidate(url) && MAIL_HREF.test(url),
      },
    }),
  ];
}

const CONTENT_CLASS =
  'outline-none text-[14.5px] leading-relaxed [&_h2]:mb-1.5 [&_h2]:mt-5 [&_h2]:font-display [&_h2]:text-[19px] [&_h2]:font-semibold [&_h2]:text-text [&_h3]:mb-1 [&_h3]:mt-4 [&_h3]:font-semibold [&_h3]:text-text [&_p]:my-2 [&_p]:text-text-muted [&_li]:my-1 [&_li]:text-text-muted [&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_code]:rounded-[5px] [&_code]:border [&_code]:border-border [&_code]:bg-surface-2 [&_code]:px-1.5 [&_code]:font-mono [&_code]:text-[12.5px] [&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-md [&_pre]:border [&_pre]:border-border [&_pre]:bg-surface-2 [&_pre]:p-3 [&_blockquote]:my-3 [&_blockquote]:border-l-[3px] [&_blockquote]:border-accent-muted [&_blockquote]:bg-surface-2 [&_blockquote]:px-3.5 [&_blockquote]:py-2 [&_blockquote]:text-text-muted';

export interface RichTextEditorProps {
  /** The document in `format`. Only the INITIAL value seeds the editor (see the sync note). */
  readonly value: string;
  /** Called on an edit only: seeding the editor never calls it. */
  readonly onChange: (value: string) => void;
  readonly label: string;
  readonly format: RichTextFormat;
  /** The editing surface's size and padding, and any styling only its format needs. */
  readonly contentClassName: string;
  /** Shows the document through the same schema, with no toolbar and no editing: what the
   * schema does not define is dropped here too. */
  readonly readOnly?: boolean;
}

export function RichTextEditor({
  value,
  onChange,
  label,
  format,
  contentClassName,
  readOnly = false,
}: RichTextEditorProps) {
  const editor = useEditor({
    extensions: extensions(format, readOnly),
    content: value,
    editable: !readOnly,
    editorProps: {
      attributes: { 'aria-label': label, class: `${contentClassName} ${CONTENT_CLASS}` },
    },
    onUpdate: ({ editor: instance }) => {
      onChange(read(instance, format));
    },
  });

  // Seed the editor when the parent swaps document (new skill vs editing an existing one).
  // It deliberately does NOT mirror every parent change back in: the parent's value comes
  // FROM onUpdate, so echoing it would reset the selection on each keystroke.
  useEffect(() => {
    if (editor.isDestroyed) {
      return;
    }
    if (read(editor, format).trim() === value.trim()) {
      return;
    }
    editor.commands.setContent(value, { emitUpdate: false });
    // Only when the document identity changes — value is intentionally read, not watched.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [editor]);

  return (
    <div className="flex min-w-0 flex-col">
      {!readOnly && <Toolbar editor={editor} format={format} />}
      <EditorContent editor={editor} className="min-w-0" />
    </div>
  );
}

/** Serialize the live document into the caller's format, the only one it persists. */
function read(editor: Editor, format: RichTextFormat): string {
  if (format === 'html') return editor.getHTML();
  const storage = editor.storage as { markdown?: { getMarkdown?: () => string } };
  return storage.markdown?.getMarkdown?.() ?? editor.getText();
}

const TOOL_CLASS = 'h-8 min-w-8 px-2 font-mono text-[13px]';

/** Every button maps to a construct the format carries: nothing here can produce
 * something the serializer would drop. */
function Toolbar({ editor, format }: { readonly editor: Editor; readonly format: RichTextFormat }) {
  const { t } = useTranslation();

  return (
    <div
      role="toolbar"
      aria-label={t('richText.toolbarLabel')}
      className="flex flex-wrap items-center gap-1 border-b border-border bg-surface-2 px-3 py-1.5"
    >
      {TOOLS[format].map((tool) => {
        if (tool === LINK) {
          return (
            <RichTextLinkButton
              key={LINK}
              editor={editor}
              className={cn(
                TOOL_CLASS,
                editor.isActive('link') ? 'bg-surface-3 text-text' : 'text-text-muted',
              )}
            />
          );
        }
        const on = tool.active(editor);
        const label = t(`richText.format.${tool.key}`);
        return (
          <Button
            key={tool.key}
            type="button"
            variant="ghost"
            size="sm"
            aria-label={label}
            aria-pressed={on}
            title={label}
            onClick={() => tool.run(editor)}
            className={cn(TOOL_CLASS, on ? 'bg-surface-3 text-text' : 'text-text-muted')}
          >
            {tool.glyph}
          </Button>
        );
      })}
    </div>
  );
}
