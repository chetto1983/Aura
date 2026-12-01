// SandboxedHtmlPreview shows a mail's HTML as the recipient's client would, read-only, after
// akkaraponph/email-management's SandboxedEmailPreview (Apache-2.0, @3157a06). The HTML is the
// agent's draft, not the cockpit's: an empty sandbox gives the frame no scripts, forms, popups,
// navigation or origin, and the CSP stops every fetch, so a remote image or font cannot tell
// a sender the draft was opened. Inline styles still render, which is what makes it faithful.
// chat/artifacts/renderers/HtmlPreview allows scripts for artifacts and is not this.

const PREVIEW_CSP =
  "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; base-uri 'none'; form-action 'none'";

/** The frame's whole document: the policy metas come before the draft so they bind it. */
function previewDocument(html: string): string {
  return [
    '<!doctype html><html><head><meta charset="utf-8">',
    `<meta http-equiv="Content-Security-Policy" content="${PREVIEW_CSP}">`,
    '<meta name="referrer" content="no-referrer">',
    '<style>body{margin:0;padding:12px 14px;font:14px/1.5 system-ui,sans-serif;color:#1f2328;background:#fff;overflow-wrap:anywhere}</style>',
    `</head><body>${html}</body></html>`,
  ].join('');
}

export interface SandboxedHtmlPreviewProps {
  readonly html: string;
  readonly title: string;
}

export function SandboxedHtmlPreview({ html, title }: SandboxedHtmlPreviewProps) {
  return (
    <iframe
      title={title}
      sandbox=""
      referrerPolicy="no-referrer"
      srcDoc={previewDocument(html)}
      className="block h-64 w-full rounded-md border border-border"
    />
  );
}
