import { useTranslation } from 'react-i18next';
import ReactMarkdown from 'react-markdown';
import { baseMarkdownComponents, buildRehypePlugins, remarkPlugins } from '../markdownConfig';
import type { DisplayDocument } from './types';
import { DisplayCardShell } from './DisplayCardShell';
import { useCopyAction } from './useCopyAction';
import { Button } from '@/components/ui/button';

// DocumentDisplay (D-10 / D-04): renders a web_fetch document's sanitized markdown
// through the SAME shared markdown pipeline as the chat lane (markdownConfig — the
// HARDEN-08 rehype-sanitize chokepoint), and images render (elysia's prose-img:hidden
// is dropped). A Copy-text control copies the raw markdown. A `[n]` here is the page's own
// footnote, never one of Aura's sources, so it stays text.
// The document heading follows Tool UI Link Preview's compact title/domain frame
// (49a870286facdbf28160cd647f0d337ebdc9b275, MIT LICENSE.tool-ui).

export interface DocumentDisplayProps {
  readonly payload: {
    readonly document?: DisplayDocument;
    readonly title?: string;
  };
}

const rehypePlugins = buildRehypePlugins();

export function DocumentDisplay({ payload }: DocumentDisplayProps) {
  const { t } = useTranslation();
  const { copied, copy } = useCopyAction();
  const doc = payload.document;
  const label = t('display.type.document');

  const content = doc?.content_md ?? '';
  const actions =
    content.length > 0 ? (
      <Button
        type="button"
        onClick={() => {
          copy(content);
        }}
        aria-label={t('display.document.copyAria')}
        variant="outline"
        className="px-3 text-[0.75rem] text-text-muted hover:text-text"
      >
        {copied ? t('display.document.copied') : t('display.document.copy')}
      </Button>
    ) : undefined;

  if (content.length === 0) {
    return (
      <DisplayCardShell label={label}>
        <div className="flex flex-col items-center gap-1 py-8 text-center">
          <p className="text-sm font-medium text-text">{t('display.document.emptyHeading')}</p>
          <p className="text-[0.75rem] text-text-faint">{t('display.document.emptyBody')}</p>
        </div>
      </DisplayCardShell>
    );
  }

  const title = doc?.title ?? payload.title;

  return (
    <DisplayCardShell label={label} {...(actions !== undefined ? { actions } : {})}>
      {title !== undefined && title.length > 0 ? (
        <div data-slot="link-preview" className="mb-3 border-b border-border pb-3">
          {doc?.url ? <p className="mb-1 truncate text-xs text-text-faint">{doc.url}</p> : null}
          <p className="font-display text-lg leading-tight text-text">{title}</p>
        </div>
      ) : null}
      <div className="prose-sm max-w-none text-sm leading-relaxed text-text-muted [&_h1]:mb-2 [&_h1]:mt-3 [&_h1]:text-base [&_h1]:font-medium [&_h1]:text-text [&_h2]:mb-2 [&_h2]:mt-3 [&_h2]:text-sm [&_h2]:font-medium [&_h2]:text-text [&_li]:my-1 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:ps-5 [&_p]:my-2 [&_ul]:my-2 [&_ul]:list-disc [&_ul]:ps-5">
        <ReactMarkdown
          remarkPlugins={remarkPlugins}
          rehypePlugins={rehypePlugins}
          components={baseMarkdownComponents}
        >
          {content}
        </ReactMarkdown>
      </div>
    </DisplayCardShell>
  );
}
