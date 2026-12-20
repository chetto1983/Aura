import { ActivityToggle } from '../activity/ActivityToggle';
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
      className="flex min-w-0 shrink-0 items-center justify-end gap-1 border-b border-border px-3 py-1.5"
    >
      {/* Aura and its team on the left; the row's own controls keep the right. */}
      <div className="mr-auto flex min-w-0 items-center gap-1">
        <AgentPresence />
        <WorkerActivityButton />
      </div>
      <VoiceModeToggle />
      {/* 37F plan 14: hasInternalShare/hasPublicShare are hardcoded false — no share-list data
          hook exists yet. Plan 37F-15 (which mounts the actual ShareModal in AppShell.tsx) wires
          the real query alongside it. Tracked as a Known Stub in 37F-14-SUMMARY.md. */}
      <ShareToggle hasInternalShare={false} hasPublicShare={false} onOpen={onShareOpen} />
      <ActivityToggle active={activityActive} onToggle={onActivityToggle} />
      <ArtifactsToggle active={artifactsActive} onToggle={onArtifactsToggle} />
    </div>
  );
}
