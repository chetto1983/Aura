import {
  Suspense,
  lazy,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type RefObject,
} from 'react';
import { useTranslation } from 'react-i18next';
import { MapPin } from 'lucide-react';
import type { Asset } from '../attachments/types';
import { focusIsLost } from '../../a11y/focusTrap';
import { useSidePanelSlot } from '../../shell/sidePanelContext';
import { ArtifactVersionStepper } from './ArtifactVersionStepper';
import { groupArtifactVersions, versionOf } from './artifactVersions';
import { PinList } from './pins/PinList';
import { packPins } from './pins/packPins';
import { usePins } from './pins/usePins';
import { PreviewLoading, type RendererProps } from './renderers/PreviewStatus';
import { PreviewCloseGuardContext } from './renderers/previewCloseGuardContext';
import { useThreadArtifacts } from './useThreadArtifacts';
import { Button } from '@/components/ui/button';

const HtmlArtifactViewer = lazy(() => import('./HtmlArtifactViewer'));

interface NewestRun {
  readonly groupKey: string;
  readonly assetIds: readonly string[];
}

// A step or a follow remounts the keyed viewer, and the focused control goes with it: put focus
// back on the stepper button that was pressed, or on the root, unless it is somewhere else. Both
// renderings share it (the drawer focuses only a new tenant). The first mount is not a step.
function useStepFocus(assetId: string): RefObject<HTMLDivElement | null> {
  const root = useRef<HTMLDivElement>(null);
  const lastStep = useRef<string | null>(null);
  const shownAsset = useRef(assetId);
  useEffect(() => {
    const element = root.current;
    if (element === null) return;
    const onFocusIn = (event: FocusEvent) => {
      lastStep.current = versionStepOf(event.target);
    };
    // Focus that moves into the artifact's frame fires no focusin out here, only this window's
    // blur with the frame as the active element (measured in Chromium, 2026-12-18).
    const onWindowBlur = () => {
      lastStep.current = versionStepOf(document.activeElement);
    };
    element.addEventListener('focusin', onFocusIn);
    window.addEventListener('blur', onWindowBlur);
    return () => {
      element.removeEventListener('focusin', onFocusIn);
      window.removeEventListener('blur', onWindowBlur);
    };
  }, []);
  useEffect(() => {
    const element = root.current;
    if (shownAsset.current === assetId) return;
    shownAsset.current = assetId;
    if (element === null || !focusIsLost()) return;
    const step = lastStep.current;
    const button =
      step === null
        ? null
        : element.querySelector<HTMLElement>(`[data-version-step="${step}"]:not(:disabled)`);
    (button ?? element).focus({ preventScroll: true });
  }, [assetId]);
  return root;
}

// Escape in comment mode ends it and leaves the panel open. Both hosts close on Escape from a
// native listener (the desktop aside, the drawer's document) that skips a handled key; React's
// delegated onKeyDown runs after the aside's, so this one is native, on the root inside both.
function useEscapeEndsCommenting(
  root: RefObject<HTMLDivElement | null>,
  commenting: boolean,
  setCommenting: (on: boolean) => void,
) {
  useEffect(() => {
    const element = root.current;
    if (!commenting || element === null) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      event.preventDefault();
      event.stopPropagation();
      setCommenting(false);
    };
    element.addEventListener('keydown', onKeyDown);
    return () => {
      element.removeEventListener('keydown', onKeyDown);
    };
  }, [commenting, root, setCommenting]);
}

/** The version on show since the panel last moved, if it was the newest while shown. */
interface Showing {
  readonly assetId: string;
  /** A newer version landed while this one held unsent pins. */
  readonly heldBack: boolean;
}

// Only the newest version takes pins: an older one that comes into view with pins took them as
// the newest, and a view remounted at the `lg` breakpoint finds them again.
function showingNow(
  showing: Showing | null,
  assetId: string,
  isNewest: boolean,
  unsent: boolean,
): Showing | null {
  if (isNewest) return { assetId, heldBack: false };
  if (showing?.assetId !== assetId) return unsent ? { assetId, heldBack: true } : null;
  return { assetId, heldBack: showing.heldBack || unsent };
}

function versionStepOf(target: EventTarget | null): string | null {
  return target instanceof HTMLElement ? (target.dataset.versionStep ?? null) : null;
}

/** One HTML artifact in the side panel; the viewer's own header carries the close control and,
 *  for an artifact with several versions, the stepper between them. The newest version also
 *  takes pins: it loads with the picker, which stays inert until "Commenta". A version held back
 *  by its pins keeps the picker until it is left, so its frame never reloads under them. */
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
  // The follow below reads the slot when it fires: a new slot object is not a new version.
  const slotRef = useRef(slot);
  useEffect(() => {
    slotRef.current = slot;
  }, [slot]);
  const { data } = useThreadArtifacts(conversationId);
  const groups = useMemo(() => groupArtifactVersions(data ?? []), [data]);
  const found = versionOf(groups, artifact.assetId);
  const versions = found?.group.versions;
  const newest = versions?.at(-1);
  const groupKey = found?.group.key;
  // An artifact the list does not know yet is not known to be the newest: it loads without the
  // picker, and reloads once with it if the list then says it is.
  const isNewest = newest?.assetIds.includes(artifact.assetId) === true;

  const frame = useRef<HTMLIFrameElement>(null);
  const { pins, commenting, setCommenting, setNote, remove, clear } = usePins(
    frame,
    artifact.assetId,
    slot?.pinKeeper ?? null,
  );
  useEscapeEndsCommenting(root, commenting, setCommenting);
  const unsent = pins.length > 0;
  const guard = useContext(PreviewCloseGuardContext);
  const setUnsaved = guard?.setUnsaved;
  useEffect(() => {
    setUnsaved?.(unsent);
  }, [setUnsaved, unsent]);
  useEffect(
    () => () => {
      setUnsaved?.(false);
    },
    [setUnsaved],
  );
  // A step or a version offer with unsent pins is held once, as a close is; like the close, the
  // hold ends when no pin is left to lose.
  const [stepHeld, setStepHeld] = useState(false);
  if (!unsent && stepHeld) setStepHeld(false);
  const goTo = (target: Asset) => {
    if (unsent && !stepHeld) {
      setStepHeld(true);
      return;
    }
    slot?.openArtifact(
      { assetId: target.id, fileName: target.file_name, mimeType: target.mime_type },
      from,
    );
  };
  // A newer version that lands while the shown one, then the newest, holds unsent pins does not
  // pull the panel along (the follow below): the panel is held back, and offers the newest until
  // it leaves this version, even once the pins are sent or removed. The held-back version keeps
  // its picker until then, so its frame does not reload: not under the pins' markers, and not
  // once they are gone, which would drop the state the operator gave the artifact. It takes no
  // new pin, as only the newest does.
  const [showing, setShowing] = useState<Showing | null>(null);
  const nextShowing = showingNow(showing, artifact.assetId, isNewest, unsent);
  if (nextShowing?.assetId !== showing?.assetId || nextShowing?.heldBack !== showing?.heldBack) {
    setShowing(nextShowing);
  }
  const heldBack = nextShowing?.heldBack === true;
  if (commenting && !isNewest) setCommenting(false);

  // The pins become composer text the operator reads and sends; the list and comment mode end
  // with it, so a pick the frame posts afterwards is dropped until "Commenta" is pressed again.
  // Outside the shell there is no composer to send to.
  const sendPins =
    slot === null
      ? undefined
      : () => {
          const boxPath = newest?.asset.metadata?.box_path;
          const text = packPins({
            fileName: artifact.fileName,
            version:
              found !== null && versions !== undefined && versions.length > 1
                ? { index: found.index + 1, count: versions.length }
                : null,
            boxPath: typeof boxPath === 'string' && boxPath !== '' ? boxPath : null,
            pins,
          });
          clear();
          setCommenting(false);
          slot.draftToComposer(text);
        };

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
    if (unsent) return;
    slotRef.current?.openArtifact(
      {
        assetId: newest.asset.id,
        fileName: newest.asset.file_name,
        mimeType: newest.asset.mime_type,
      },
      from,
    );
  }, [artifact.assetId, from, groupKey, newest, unsent]);

  const stepper =
    found !== null && versions !== undefined && versions.length > 1 ? (
      <ArtifactVersionStepper
        index={found.index}
        count={versions.length}
        onStep={(delta) => {
          const target = versions[found.index + delta]?.asset;
          if (target !== undefined) goTo(target);
        }}
      />
    ) : undefined;

  const offer =
    heldBack && newest !== undefined && versions !== undefined ? (
      <Button
        variant="ghost"
        size="sm"
        onClick={() => {
          goTo(newest.asset);
        }}
        className="text-accent-text"
      >
        {t('artifacts.pins.newer', { n: versions.length })}
      </Button>
    ) : undefined;

  const comment = isNewest ? (
    <Button
      variant="ghost"
      size="sm"
      aria-pressed={commenting}
      onClick={() => {
        setCommenting(!commenting);
      }}
      className={commenting ? 'bg-surface-2 text-accent-text' : ''}
    >
      <MapPin />
      <span>{t('artifacts.pins.comment')}</span>
    </Button>
  ) : undefined;

  return (
    <div ref={root} tabIndex={-1} className="h-full min-h-0 outline-none">
      <Suspense fallback={<PreviewLoading />}>
        <HtmlArtifactViewer
          key={artifact.assetId}
          {...artifact}
          expanded
          onClose={onClose}
          headerExtra={
            <>
              {stepper}
              {offer}
              {comment}
            </>
          }
          closeLabel={t(
            from === 'list' ? 'artifacts.workspace.backToList' : 'artifacts.workspace.closePanel',
          )}
          annotate={isNewest || heldBack}
          frameRef={frame}
          footer={
            unsent ? (
              <>
                {stepHeld || guard?.held === true ? (
                  <p role="alert" className="bg-warning/15 px-4 py-2 text-[13px] text-text">
                    {t('artifacts.pins.held', { count: pins.length })}
                  </p>
                ) : null}
                <PinList pins={pins} onNote={setNote} onRemove={remove} onSend={sendPins} />
              </>
            ) : undefined
          }
        />
      </Suspense>
    </div>
  );
}
