import { describe, expect, it } from 'vitest';
import { sidecarsRefetchInterval, type SidecarStatus } from '../sidecarsApi';

const sidecar = (state: SidecarStatus['state']): SidecarStatus => ({
  name: 'aura-stt',
  backend: 'stt',
  wanted: true,
  state,
  health: 'none',
});

describe('sidecarsRefetchInterval', () => {
  it('follows a starting container until it settles', () => {
    expect(sidecarsRefetchInterval([sidecar('starting')])).toBe(5000);
  });

  it('stops polling once nothing is starting', () => {
    for (const state of ['running', 'stopped', 'missing', 'unknown', 'start_failed'] as const) {
      expect(sidecarsRefetchInterval([sidecar(state)])).toBe(false);
    }
    expect(sidecarsRefetchInterval(undefined)).toBe(false);
  });
});
