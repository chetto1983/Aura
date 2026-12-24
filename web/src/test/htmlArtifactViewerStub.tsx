import type { ReactNode, RefObject } from 'react';

// The real viewer frames a sealed /render document. Side panel tests mock it with this: its ✕
// is a button named after the asset (test id `viewer-<assetId>`) and labelled `closeLabel`, and it
// renders the header extras, a blank frame that says whether it asked for the picker
// (`data-annotate`), and what it is given over and under it. A test posts from the frame's window as the
// picker would.
// Use: vi.mock('../chat/artifacts/HtmlArtifactViewer', () => import('../test/htmlArtifactViewerStub')).
export default function HtmlArtifactViewerStub({
  assetId,
  onClose,
  closeLabel,
  versions,
  headerExtra,
  annotate,
  frameRef,
  overlay,
  footer,
}: {
  readonly assetId: string;
  readonly onClose?: () => void;
  readonly closeLabel?: string;
  readonly versions?: ReactNode;
  readonly headerExtra?: ReactNode;
  readonly annotate?: boolean;
  readonly frameRef?: RefObject<HTMLIFrameElement | null>;
  readonly overlay?: ReactNode;
  readonly footer?: ReactNode;
}) {
  return (
    <>
      <button
        type="button"
        data-testid={`viewer-${assetId}`}
        aria-label={closeLabel}
        onClick={onClose}
      >
        close-viewer
      </button>
      {versions}
      {headerExtra}
      <iframe title="artifact frame" data-annotate={String(annotate)} ref={frameRef} />
      {overlay}
      {footer}
    </>
  );
}
