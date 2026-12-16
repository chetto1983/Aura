import { Suspense, lazy, useEffect, useMemo, useRef } from 'react';
import { useTranslation } from 'react-i18next';
import { useSidePanelSlot } from '../../shell/sidePanelContext';
import { ArtifactVersionStepper } from './ArtifactVersionStepper';
import { groupArtifactVersions, versionOf } from './artifactVersions';
import { PreviewLoading, type RendererProps } from './renderers/PreviewStatus';
import { useThreadArtifacts } from './useThreadArtifacts';

const HtmlArtifactViewer = lazy(() => import('./HtmlArtifactViewer'));

interface NewestRun {
  readonly groupKey: string;
  readonly assetIds: readonly string[];
}

/** One HTML artifact in the side panel; the viewer's own header carries the close control and,
 *  for an artifact with several versions, the stepper between them. */
export function ArtifactPanelView({
  artifact,
  from,
  conversationId,
  onClose,
}: {
  readonly artifact: RendererProps;
  readonly from: 'chat' | 'list';
  readonly conversationId: string;
  readonly onClose: () => void;
}) {
  const { t } = useTranslation();
  const slot = useSidePanelSlot();
  const { data } = useThreadArtifacts(conversationId);
  const groups = useMemo(() => groupArtifactVersions(data ?? []), [data]);
  const found = versionOf(groups, artifact.assetId);
  const versions = found?.group.versions;
  const newest = versions?.at(-1);
  const groupKey = found?.group.key;

  // A new newest version pulls the panel along only from the previous newest: stepping back to an
  // older version means the reader is comparing, and a new delivery must not take that away.
  const lastNewest = useRef<NewestRun | null>(null);
  useEffect(() => {
    if (groupKey === undefined || newest === undefined) return;
    const previous = lastNewest.current;
    lastNewest.current = { groupKey, assetIds: newest.assetIds };
    if (previous?.groupKey !== groupKey) return;
    if (previous.assetIds.includes(newest.asset.id)) return;
    if (!previous.assetIds.includes(artifact.assetId)) return;
    slot?.openArtifact(
      {
        assetId: newest.asset.id,
        fileName: newest.asset.file_name,
        mimeType: newest.asset.mime_type,
      },
      from,
    );
  }, [artifact.assetId, from, groupKey, newest, slot]);

  const stepper =
    found !== null && versions !== undefined && versions.length > 1 ? (
      <ArtifactVersionStepper
        index={found.index}
        count={versions.length}
        onStep={(delta) => {
          const target = versions[found.index + delta]?.asset;
          if (target === undefined) return;
          slot?.openArtifact(
            { assetId: target.id, fileName: target.file_name, mimeType: target.mime_type },
            from,
          );
        }}
      />
    ) : undefined;

  return (
    <Suspense fallback={<PreviewLoading />}>
      <HtmlArtifactViewer
        key={artifact.assetId}
        {...artifact}
        expanded
        onClose={onClose}
        headerExtra={stepper}
        closeLabel={t(
          from === 'list' ? 'artifacts.workspace.backToList' : 'artifacts.workspace.closePanel',
        )}
      />
    </Suspense>
  );
}
