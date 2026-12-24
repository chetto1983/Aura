import { Suspense, lazy, useEffect, useMemo, useRef, useState, type RefObject } from 'react';
import { useTranslation } from 'react-i18next';
import { Pencil } from 'lucide-react';
import type { Asset } from '../attachments/types';
import { focusIsLost } from '../../a11y/focusTrap';
import { usePhoneShell } from '../../shell/breakpoints';
import { useSidePanelSlot } from '../../shell/sidePanelContext';
import { ArtifactVersionStepper } from './ArtifactVersionStepper';
import { groupArtifactVersions, versionOf } from './artifactVersions';
import { ChangeBar } from './pins/ChangeBar';
import { ChangeCard } from './pins/ChangeCard';
import { packPins } from './pins/packPins';
import { placeCard } from './pins/placeCard';
import { usePins } from './pins/usePins';
import { PreviewLoading, type RendererProps } from './renderers/PreviewStatus';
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

// Escape closes the open box, then ends the changes, and leaves the panel open. Both hosts close on
// Escape from a native listener (the desktop aside, the drawer's document) that skips a handled
// key; React's delegated onKeyDown runs after the aside's, so this one is native, on the root
// inside both.
function useEscapeStepsBack(
  root: RefObject<HTMLDivElement | null>,
  changing: boolean,
  stepBack: () => void,
) {
  useEffect(() => {
    const element = root.current;
    if (!changing || element === null) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape' || event.defaultPrevented) return;
      event.preventDefault();
      event.stopPropagation();
      stepBack();
    };
    element.addEventListener('keydown', onKeyDown);
    return () => {
      element.removeEventListener('keydown', onKeyDown);
    };
  }, [changing, root, stepBack]);
}

// The open box holds the focus and takes it along as it closes: it goes to the root, where the next
// Escape is heard.
function useFocusAfterBox(root: RefObject<HTMLDivElement | null>, active: number | null) {
  const open = useRef(active !== null);
  useEffect(() => {
    const closed = open.current && active === null;
    open.current = active !== null;
    if (closed && focusIsLost()) root.current?.focus({ preventScroll: true });
  }, [active, root]);
}

/** The version on show since the panel last moved, if it was the newest while shown. */
interface Showing {
  readonly assetId: string;
  /** A newer version landed while this one held unsent changes. */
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
 *  takes changes: it loads with the picker, which stays inert until "Modifica". A version held back
 *  by its changes keeps the picker until it is left, so its frame never reloads under them. */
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
  const changes = usePins(frame, artifact.assetId);
  const { pins, page, active, commenting, setCommenting } = changes;
  const phone = usePhoneShell();
  useEscapeStepsBack(root, commenting || active !== null, changes.stepBack);
  useFocusAfterBox(root, active);
  // The open box counts before it has a word: a new version must not take it away.
  const unsent = pins.length > 0 || page.trim() !== '';
  const goTo = (target: Asset) => {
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

  // Everything written goes as one message of the chat; the boxes and the mode end with it, so a pick
  // the frame posts afterwards is dropped until "Modifica" is pressed again. Outside the shell there
  // is no chat to send to.
  const written = pins.filter((pin) => pin.note.trim() !== '');
  const [refused, setRefused] = useState(false);
  const onSend =
    slot === null
      ? undefined
      : {
          count: written.length + (page.trim() === '' ? 0 : 1),
          send: () => {
            const boxPath = newest?.asset.metadata?.box_path;
            const text = packPins({
              fileName: artifact.fileName,
              version:
                found !== null && versions !== undefined && versions.length > 1
                  ? { index: found.index + 1, count: versions.length }
                  : null,
              boxPath: typeof boxPath === 'string' && boxPath !== '' ? boxPath : null,
              pins: written,
              page,
            });
            const sent = slot.sendToChat(text);
            setRefused(!sent);
            if (!sent) return;
            changes.clear();
            setCommenting(false);
          },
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

  const change = isNewest ? (
    <Button
      variant="ghost"
      size="sm"
      aria-pressed={commenting}
      aria-label={t('artifacts.pins.change')}
      title={t('artifacts.pins.change')}
      onClick={() => {
        changes.open(null);
        setCommenting(!commenting);
      }}
      className={commenting ? 'bg-surface-2 text-accent-text' : ''}
    >
      <Pencil />
      <span className="max-md:hidden">{t('artifacts.pins.change')}</span>
    </Button>
  ) : undefined;

  const openPin = pins.find((pin) => pin.n === active);
  const card = { onNote: changes.setNote, onRemove: changes.remove, onSend };

  return (
    <div ref={root} tabIndex={-1} className="h-full min-h-0 outline-none">
      <Suspense fallback={<PreviewLoading />}>
        <HtmlArtifactViewer
          key={artifact.assetId}
          {...artifact}
          expanded
          onClose={onClose}
          versions={
            stepper === undefined && offer === undefined ? undefined : (
              <>
                {stepper}
                {offer}
              </>
            )
          }
          headerExtra={change}
          closeLabel={t(
            from === 'list' ? 'artifacts.workspace.backToList' : 'artifacts.workspace.closePanel',
          )}
          annotate={isNewest || heldBack}
          frameRef={frame}
          overlay={
            !phone && openPin !== undefined && changes.place !== null ? (
              <ChangeCard pin={openPin} style={placeCard(changes.place)} {...card} />
            ) : undefined
          }
          footer={
            commenting || unsent ? (
              <ChangeBar
                pins={pins}
                active={openPin}
                docked={phone}
                page={page}
                onPage={changes.setPage}
                onOpen={changes.open}
                refused={refused}
                {...card}
              />
            ) : undefined
          }
        />
      </Suspense>
    </div>
  );
}
