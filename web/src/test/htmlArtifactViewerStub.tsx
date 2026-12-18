import type { ReactNode, RefObject } from 'react';

// The real viewer frames a sealed /render document. Side panel tests mock it with this: its ✕
// is a button named after the asset (test id `viewer-<assetId>`), and it renders the header
// extras, a blank frame and the footer it is given.
// Use: vi.mock('../chat/artifacts/HtmlArtifactViewer', () => import('../test/htmlArtifactViewerStub')).
export default function HtmlArtifactViewerStub({
  assetId,
  onClose,
  headerExtra,
  frameRef,
  footer,
}: {
  readonly assetId: string;
  readonly onClose?: () => void;
  readonly headerExtra?: ReactNode;
  readonly frameRef?: RefObject<HTMLIFrameElement | null>;
  readonly footer?: ReactNode;
}) {
  return (
    <>
      <button type="button" data-testid={`viewer-${assetId}`} onClick={onClose}>
        close-viewer
      </button>
      {headerExtra}
      <iframe title="artifact frame" ref={frameRef} />
      {footer}
    </>
  );
}
