// ledClass + chipClass map a status to its control-panel color: active is a steady green,
// awaiting-approval an amber that pulses for attention, paused a steady amber, anything else a
// muted dot. The scheduler board and the Activity panel share them.
export function ledClass(status: string): string {
  if (status === 'active') return 'bg-success';
  if (status === 'pending_approval') return 'bg-warning animate-pulse';
  if (status === 'paused') return 'bg-warning';
  return 'bg-text-muted';
}

export function chipClass(status: string): string {
  if (status === 'active') return 'text-success border-success/40';
  if (status === 'pending_approval' || status === 'paused') return 'text-warning border-warning/40';
  return 'text-text-muted border-border';
}
