import { lazy, type ReactNode } from 'react';
import type { PreviewKind } from '../artifactMeta';
import type { RendererProps } from './PreviewStatus';
import { CraftPreview } from './CraftPreview';
import EditInCraft from './EditInCraft';
import { MediaStage } from './MediaStage';

// previewDispatch — the one place a PreviewKind becomes a renderer. The cockpit modal and the
// share page previewed the same assets through two identical switches; a seventh kind (video)
// made them long enough for the duplication gate to fail, which is the gate doing its job:
// a kind added to one and forgotten in the other is a silent blank frame on that surface.
//
// Each renderer keeps its own lazy boundary (D-08). PDF and supported Office formats open
// directly in the installed Craft apps, or are downloaded on a phone. Images and video retain
// their players/viewers and offer Craft editing through EditInCraft, centred on a MediaStage here
// and not in the renderers,
// which a chat message also mounts at its own card width. Callers differ only in what
// "no safe renderer" looks like, so that arm is a prop. This is a component rather than a plain
// function because the file defines the lazy renderers, and a module that exports a
// non-component alongside them loses fast refresh (only-export-components, the same rule
// assetSourceContext.ts documents).

const ImagePreview = lazy(() => import('./ImagePreview'));
const TextPreview = lazy(() => import('./TextPreview'));
const HtmlPreview = lazy(() => import('./HtmlPreview'));
const VideoPreview = lazy(() => import('./VideoPreview'));
const AudioPreview = lazy(() => import('./AudioPreview'));

export interface PreviewByKindProps {
  readonly kind: PreviewKind;
  readonly asset: RendererProps;
  /** What to show for a kind no renderer may open — SVG chief among them. */
  readonly downloadFallback: ReactNode;
}

export function PreviewByKind({ kind, asset, downloadFallback }: PreviewByKindProps): ReactNode {
  switch (kind) {
    case 'image':
      return (
        <EditInCraft app="photocraft" asset={asset}>
          <ImagePreview {...asset} />
        </EditInCraft>
      );
    case 'pdf':
      return <CraftPreview app="pdfcraft" asset={asset} />;
    case 'text':
      return <TextPreview {...asset} />;
    case 'html':
      return <HtmlPreview {...asset} />;
    case 'docx':
      return <CraftPreview app="wordcraft" asset={asset} />;
    case 'xlsx':
      return <CraftPreview app="gridcraft" asset={asset} />;
    case 'pptx':
      return <CraftPreview app="deckcraft" asset={asset} />;
    case 'video':
      return (
        <EditInCraft app="filmcraft" asset={asset}>
          <MediaStage>
            <VideoPreview {...asset} className="w-fit max-w-full" />
          </MediaStage>
        </EditInCraft>
      );
    case 'audio':
      return (
        <MediaStage>
          <AudioPreview {...asset} />
        </MediaStage>
      );
    case 'download':
      return downloadFallback;
  }
}
