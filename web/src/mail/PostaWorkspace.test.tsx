import { act, fireEvent, render, screen } from '@testing-library/react';
import { afterEach, describe, expect, it } from 'vitest';
import { PostaWorkspace } from './PostaWorkspace';
import i18n from '@/i18n/i18n';
import { MODES } from '@/shell/modes';

afterEach(async () => {
  await act(() => i18n.changeLanguage('en'));
});

function frames(container: HTMLElement) {
  return container.querySelectorAll('iframe');
}

function firstFrame(container: HTMLElement): HTMLIFrameElement {
  const frame = container.querySelector('iframe');
  if (!frame) throw new Error('no frame');
  return frame;
}

describe('PostaWorkspace', () => {
  it('frames the mail client on this origin, unsandboxed, with the clipboard allowed', () => {
    const { container } = render(<PostaWorkspace active />);

    expect(frames(container)).toHaveLength(1);
    const frame = firstFrame(container);
    expect(frame.getAttribute('src')).toBe('/MailClient/');
    expect(frame.getAttribute('allow')).toBe('clipboard-read; clipboard-write');
    // Gofer runs as cockpit code on the one origin: a sandbox would cut its cookies and
    // storage off, and its own containment is basepath.js and the message-body sandbox.
    expect(frame.hasAttribute('sandbox')).toBe(false);
  });

  // Operator, 2026-12-11: the surface is "Mail" in English and "Posta" in Italian.
  it.each([
    ['en', 'Mail', 'Loading Mail...'],
    ['it', 'Posta', 'Carico la Posta...'],
  ])('is labelled in %s, and says so while the client loads', async (lang, label, loading) => {
    await act(() => i18n.changeLanguage(lang));
    const { container } = render(<PostaWorkspace active />);

    expect(i18n.t('shell.modes.posta')).toBe(label);
    expect(i18n.t('shell.modesCompact.posta')).toBe(label);
    expect(screen.getByTitle(label)).toBe(frames(container)[0]);
    expect(screen.getByRole('status').textContent).toBe(loading);
    fireEvent.load(firstFrame(container));
    expect(screen.queryByRole('status')).toBeNull();
  });

  it('loads nothing until Posta is first opened', () => {
    const { container } = render(<PostaWorkspace active={false} />);
    expect(frames(container)).toHaveLength(0);
  });

  it('keeps the one frame, unreloaded, across a re-render and a trip to another mode', () => {
    const { container, rerender } = render(<PostaWorkspace active />);
    const frame = firstFrame(container);

    rerender(<PostaWorkspace active />);
    rerender(<PostaWorkspace active={false} />);
    expect(frames(container)).toHaveLength(1);
    expect(frames(container)[0]).toBe(frame);
    expect(frame.closest('[hidden], .hidden')).not.toBeNull();

    rerender(<PostaWorkspace active />);
    expect(frames(container)).toHaveLength(1);
    expect(frames(container)[0]).toBe(frame);
    expect(frame.closest('[hidden], .hidden')).toBeNull();
    expect(frame.getAttribute('src')).toBe('/MailClient/');
  });

  it('is listed right after Chat among the modes', () => {
    expect(MODES.indexOf('posta')).toBe(MODES.indexOf('chat') + 1);
  });
});
