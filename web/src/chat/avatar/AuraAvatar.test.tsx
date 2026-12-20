import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { AuraAvatar } from './AuraAvatar';
import { AVATAR_POSES, VOICE_POSES } from './poses';

// The avatar is decoration over words that already carry the state, so the contract worth
// pinning is: every pose the surface renders is in the DOM from the first render (a pose
// change is a crossfade, never a fetch), exactly one is shown, CSS can key motion on the
// pose, and none of it reaches the accessibility tree.

const images = () => [...screen.getByTestId('aura-avatar').querySelectorAll('img')];
const active = () => images().filter((img) => img.hasAttribute('data-active'));

describe('AuraAvatar', () => {
  it('renders the surface’s poses and shows only the current one', () => {
    const { rerender } = render(<AuraAvatar pose="listening" poses={VOICE_POSES} />);
    expect(images().map((img) => img.dataset.pose)).toEqual([...VOICE_POSES]);
    expect(active().map((img) => img.dataset.pose)).toEqual(['listening']);

    const before = images();
    rerender(<AuraAvatar pose="speaking" poses={VOICE_POSES} />);
    expect(active().map((img) => img.dataset.pose)).toEqual(['speaking']);
    expect(images()).toEqual(before);
  });

  it('leaves out the poses another surface renders', () => {
    render(<AuraAvatar pose="idle" poses={['idle', 'error']} />);
    const shown = images().map((img) => img.dataset.pose);
    expect(shown).toEqual(['idle', 'error']);
    expect(shown).not.toContain('listening');
  });

  it.each(AVATAR_POSES.map(({ name }) => name))('publishes the %s pose to CSS', (pose) => {
    render(<AuraAvatar pose={pose} poses={[pose]} />);
    expect(screen.getByTestId('aura-avatar').dataset.pose).toBe(pose);
  });

  it('hides the avatar from assistive tech', () => {
    render(<AuraAvatar pose="idle" poses={VOICE_POSES} />);
    const avatar = screen.getByTestId('aura-avatar');
    expect(avatar.getAttribute('aria-hidden')).toBe('true');
    for (const img of images()) expect(img.getAttribute('alt')).toBe('');
  });
});
