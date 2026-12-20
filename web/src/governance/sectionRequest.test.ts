import { describe, expect, it } from 'vitest';
import { requestGovernanceSection, takeGovernanceSection } from './sectionRequest';

describe('sectionRequest', () => {
  it('hands a request over once', () => {
    requestGovernanceSection('scheduler');
    expect(takeGovernanceSection()).toBe('scheduler');
    expect(takeGovernanceSection()).toBeNull();
  });
});
