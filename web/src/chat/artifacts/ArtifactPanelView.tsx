import { Suspense, lazy, useEffect, useMemo, useRef, type RefObject } from 'react';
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

// A step or a follow remounts the keyed viewer, and the focused control goes with it: put focus
// back on the stepper button that was pressed, or on the root, unless it is somewhere else. Both
// renderings share it (the drawer only focuses when it opens). The first mount is not a step.
function useStepFocus(assetId: string): RefObject<HTMLDivElement | null> {
  const root = useRef<HTMLDivElement>(null);
  const lastStep = useRef<string | null>(null);
  const shownAsset = useRef(assetId);
  useEffect(() => {
    const element = root.current;
    if (element === null) return;
    const onFocusIn = (event: FocusEvent) => {
      lastStep.current =
        event.target instanceof HTMLElement ? (event.target.dataset.versionStep ?? null) : null;
    };
    element.addEventListener('focusin', onFocusIn);
    return () => {
      element.removeEventListener('focusin', onFocusIn);
    };
  }, []);
  useEffect(() => {
    const element = root.current;
    if (shownAsset.current === assetId) return;
    shownAsset.current = assetId;
    const active = document.activeElement;
    if (element === null || (active !== null && active !== document.body && active.isConnected)) {
      return;
    }
    const step = lastStep.current;
    const button =
      step === null
        ? null
        : element.querySelector<HTMLElement>(`[data-version-step="${step}"]:not(:disabled)`);
    (button ?? element).focus({ preventScroll: true });
  }, [assetId]);
  return root;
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
  const root = useStepFocus(artifact.assetId);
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
    <div ref={root} tabIndex={-1} className="h-full min-h-0 outline-none">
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
    </div>
  );
}
