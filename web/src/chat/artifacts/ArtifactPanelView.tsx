import { Suspense, lazy } from 'react';
import { PreviewLoading, type RendererProps } from './renderers/PreviewStatus';

const HtmlArtifactViewer = lazy(() => import('./HtmlArtifactViewer'));

/** One HTML artifact in the side panel; the viewer's own header carries the close control. */
export function ArtifactPanelView({
  artifact,
  onClose,
}: {
  readonly artifact: RendererProps;
  readonly onClose: () => void;
}) {
  return (
    <Suspense fallback={<PreviewLoading />}>
      <HtmlArtifactViewer key={artifact.assetId} {...artifact} expanded onClose={onClose} />
    </Suspense>
  );
}
