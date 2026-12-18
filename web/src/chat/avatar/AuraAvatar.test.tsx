import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { AuraAvatar } from './AuraAvatar';
import { AVATAR_POSE_SOURCES } from './poses';

const AVATAR_POSES = AVATAR_POSE_SOURCES.map(([pose]) => pose);

// The avatar is decoration over words that already carry the state, so the contract worth
// pinning is: every shipped pose is in the DOM from the first render (a pose change is a
// crossfade, never a fetch), exactly one is shown, CSS can key motion on the pose, and
// none of it reaches the accessibility tree.

describe('AuraAvatar', () => {
  it('renders every shipped pose and shows only the current one', () => {
    const { rerender } = render(<AuraAvatar pose="listening" />);
    const images = () => screen.getByTestId('aura-avatar').querySelectorAll('img');
    expect(images()).toHaveLength(AVATAR_POSES.length);
    const active = () => [...images()].filter((img) => img.hasAttribute('data-active'));
    expect(active().map((img) => img.dataset.pose)).toEqual(['listening']);

    const before = [...images()];
    rerender(<AuraAvatar pose="speaking" />);
    expect(active().map((img) => img.dataset.pose)).toEqual(['speaking']);
    expect([...images()]).toEqual(before);
  });

  it.each(AVATAR_POSES)('publishes the %s pose to CSS', (pose) => {
    render(<AuraAvatar pose={pose} />);
    expect(screen.getByTestId('aura-avatar').dataset.pose).toBe(pose);
  });

  it('hides the avatar from assistive tech', () => {
    render(<AuraAvatar pose="idle" />);
    const avatar = screen.getByTestId('aura-avatar');
    expect(avatar.getAttribute('aria-hidden')).toBe('true');
    for (const img of avatar.querySelectorAll('img')) expect(img.getAttribute('alt')).toBe('');
  });
});
