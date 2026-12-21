import { AgentPresence } from '../chat/presence/AgentPresence';
import { VoiceModeToggle } from '../chat/voice/VoiceModeToggle';
import { WorkerActivityButton } from '../chat/workers/WorkerActivityButton';
import { ArtifactsToggle } from './ArtifactsShell';
import { ShareToggle } from './ShareShell';

interface ChatWorkspaceControlsProps {
  readonly artifactsActive: boolean;
  readonly onArtifactsToggle: () => void;
  readonly activityActive: boolean;
  readonly onActivityToggle: () => void;
  readonly onShareOpen: () => void;
}

// While the Activity panel shows, the disc is at its head: this holds the disc's footprint so the
// row keeps its height and the buttons do not move. The first box wears the disc's own class, so
// one rule sizes both; the second is the line under it.
function PresenceSpace() {
  return (
    <>
      <div aria-hidden="true" data-testid="presence-space" className="aura-presence__disc" />
      <div
        aria-hidden="true"
        data-testid="presence-space"
        className="col-span-full row-start-2 h-[0.9375rem] md:col-span-1 md:col-start-2"
      />
    </>
  );
}

export function ChatWorkspaceControls({
  artifactsActive,
  onArtifactsToggle,
  activityActive,
  onActivityToggle,
  onShareOpen,
}: ChatWorkspaceControlsProps) {
  return (
    <div
      data-chat-workspace-controls
      className="grid min-w-0 shrink-0 grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center max-[359px]:grid-cols-[minmax(0,1fr)_auto_auto] gap-x-1 gap-y-0.5 border-b border-border px-3 py-1.5"
    >
      <div className="col-start-1 row-start-1 flex min-w-0 items-center gap-1 md:row-span-2">
        <WorkerActivityButton />
      </div>
      {activityActive ? (
        <PresenceSpace />
      ) : (
        <AgentPresence activityActive={activityActive} onActivityToggle={onActivityToggle} />
      )}
      <div className="col-start-3 row-start-1 flex items-center justify-end gap-1 md:row-span-2">
        <VoiceModeToggle />
        {/* 37F plan 14: hasInternalShare/hasPublicShare are hardcoded false — no share-list data
          hook exists yet. Plan 37F-15 (which mounts the actual ShareModal in AppShell.tsx) wires
          the real query alongside it. Tracked as a Known Stub in 37F-14-SUMMARY.md. */}
        <ShareToggle hasInternalShare={false} hasPublicShare={false} onOpen={onShareOpen} />
        <ArtifactsToggle active={artifactsActive} onToggle={onArtifactsToggle} />
      </div>
    </div>
  );
}
