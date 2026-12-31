import { vi } from 'vitest';

/** The part of a side panel's slot that tells of the browser, with nobody at it. */
export function idleHands() {
  return {
    drivenSession: null,
    browserFreed: 0,
    handedBack: null,
    browserDriven: vi.fn(),
    browserLeft: vi.fn(),
    handBack: vi.fn(),
  };
}
