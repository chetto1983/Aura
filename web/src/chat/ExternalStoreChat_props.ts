import type { ComposerDraftPrompt } from './Composer';
import type { MainChat } from './ExternalStoreChat_history';
import type { RunUsageEvent } from './runUsage';
import type { RunSessionBaselineListener } from './useRunUsageBaseline';

export interface ExternalStoreChatProps {
  /** Conversation/thread id the run is POSTed against. */
  readonly threadId: string;
  /** The chat that never ends: read in parts, and one line. Any other when left out. */
  readonly mainChat?: MainChat;
  /** Create/select a conversation before the first send when no thread is active. */
  readonly onEnsureThread?: (initialPrompt: string, effort: string) => Promise<string>;
  readonly onUsage?: (event: RunUsageEvent) => void;
  readonly onUsageBaseline?: RunSessionBaselineListener;
  readonly allocateUsageRunId?: () => number;
  /**
   * 37B seam (mirrors onUsage): fires when a run emits an `aura.artifact` descriptor,
   * carrying its asset_id. AppShell invalidates ['assets', threadId] + drives the
   * one-time Artefatti panel auto-open (D-11). Forwarded into streamRun/streamPost.
   */
  readonly onArtifact?: (assetId: string | undefined) => void;
  readonly draftPrompt?: ComposerDraftPrompt | undefined;
  readonly onDraftPromptConsumed?: (nonce: number) => void;
  readonly onRequestDraftPrompt?: (text: string) => void;
  /** Open the thread on this turn instead of at the bottom: a search hit. */
  readonly openAt?: ThreadOpenAt | undefined;
}

/** A turn to open a thread on. Each search click makes a new one with a new nonce, so opening
 * the same hit twice scrolls twice. */
export interface ThreadOpenAt {
  readonly threadId: string;
  readonly seq: number;
  readonly nonce: number;
}
