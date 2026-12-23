import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import '../../i18n/i18n';
import { MobileAppSidebar } from '../MobileAppSidebar';

describe('MobileAppSidebar', () => {
  it('keeps every page from the phone breakpoint up', () => {
    render(
      <MobileAppSidebar activeMode="chat" onModeSelect={() => undefined}>
        list
      </MobileAppSidebar>,
    );
    expect(screen.getByRole('button', { name: 'Governance' })).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Settings' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^More/ })).toBeNull();
  });
});
