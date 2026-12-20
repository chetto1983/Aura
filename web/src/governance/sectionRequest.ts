import type { GovSection } from './govSection';

// A one-shot between a surface that opens the governance board and the board's first render:
// GovernanceWorkspace consumes it in its useState initializer, so it opens on that section once.
let requested: GovSection | null = null;

export function requestGovernanceSection(section: GovSection): void {
  requested = section;
}

export function takeGovernanceSection(): GovSection | null {
  const section = requested;
  requested = null;
  return section;
}
