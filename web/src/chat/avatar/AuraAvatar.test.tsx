import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { AuraAvatar } from './AuraAvatar';
import { AVATAR_POSES, PRESENCE_POSES, VOICE_POSES } from './poses';

// The avatar is decoration over words that already carry the state, so the contract worth
// pinning is: every pose the surface renders is in the DOM from the first render (a pose
// change is a crossfade, never a fetch), exactly one is shown, CSS can key motion on the
// pose, the head crop places each pose by its own square, and none of it reaches the
// accessibility tree.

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
    render(<AuraAvatar pose="working" poses={PRESENCE_POSES} />);
    const shown = images().map((img) => img.dataset.pose);
    expect(shown).toEqual([...PRESENCE_POSES]);
    expect(shown).not.toContain('listening');
  });

  it.each(AVATAR_POSES.map(({ name }) => name))('publishes the %s pose to CSS', (pose) => {
    render(<AuraAvatar pose={pose} poses={[pose]} />);
    expect(screen.getByTestId('aura-avatar').dataset.pose).toBe(pose);
  });

  it('places each pose by its own face square under the head crop', () => {
    render(<AuraAvatar pose="idle" poses={PRESENCE_POSES} crop="head" />);
    expect(screen.getByTestId('aura-avatar').dataset.crop).toBe('head');
    for (const img of images()) {
      const pose = AVATAR_POSES.find(({ name }) => name === img.dataset.pose);
      expect(pose).toBeDefined();
      expect(img.style.getPropertyValue('--head-x')).toBe(String(pose?.head.x));
      expect(img.style.getPropertyValue('--head-y')).toBe(String(pose?.head.y));
      expect(img.style.getPropertyValue('--head-size')).toBe(String(pose?.head.size));
    }
  });

  it('keeps the whole figure, unplaced, by default', () => {
    render(<AuraAvatar pose="idle" poses={VOICE_POSES} />);
    expect(screen.getByTestId('aura-avatar').dataset.crop).toBe('figure');
    for (const img of images()) expect(img.style.getPropertyValue('--head-x')).toBe('');
  });

  it('has a face square inside the frame for every shipped pose', () => {
    for (const { head } of AVATAR_POSES) {
      expect(head.size).toBeGreaterThan(0);
      expect(head.x).toBeGreaterThanOrEqual(0);
      expect(head.y).toBeGreaterThanOrEqual(0);
      expect(head.x + head.size).toBeLessThanOrEqual(440);
      expect(head.y + head.size).toBeLessThanOrEqual(460);
    }
  });

  it('hides the avatar from assistive tech', () => {
    render(<AuraAvatar pose="idle" poses={VOICE_POSES} />);
    const avatar = screen.getByTestId('aura-avatar');
    expect(avatar.getAttribute('aria-hidden')).toBe('true');
    for (const img of images()) expect(img.getAttribute('alt')).toBe('');
  });
});
