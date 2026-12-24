import { fireEvent, screen } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { button, deliver, setup, shown, V1, V2, V3 } from '../../test/artifactPanel';
import { htmlVersion } from '../../test/htmlArtifactVersions';

vi.mock('../attachments/api', () => ({ listThreadAssets: vi.fn() }));
vi.mock('./HtmlArtifactViewer', () => import('../../test/htmlArtifactViewerStub'));

beforeEach(() => {
  localStorage.clear();
});

describe('ArtifactPanelView stepper', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });
  afterEach(async () => {
    await i18n.changeLanguage('en');
  });

  it('shows the version stepper for a grouped artifact', async () => {
    setup([V1, V2, V3], 'v2');
    expect(await screen.findByText('v2 of 3')).toBeTruthy();
    expect(button('Previous version')).toBeTruthy();
    expect(button('Next version')).toBeTruthy();
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    setup([V1, V2, V3], 'v2');
    expect(await screen.findByText('v2 di 3')).toBeTruthy();
    expect(button('Versione precedente')).toBeTruthy();
    expect(button('Versione successiva')).toBeTruthy();
  });

  it('opens the version the card delivered', async () => {
    setup([V1, V2], 'v1');
    expect(await screen.findByText('v1 of 2')).toBeTruthy();
  });

  it('finds a delivery collapsed into the run of an older version', async () => {
    setup([V1, htmlVersion('v1-again', 2, 'A'), htmlVersion('v2', 3, 'B')], 'v1-again');
    expect(await screen.findByText('v1 of 2')).toBeTruthy();
  });

  it('steps to the next version, keeping where the artifact was opened from', async () => {
    const { openArtifact } = setup([V1, V2, V3], 'v2', 'list');
    await screen.findByText('v2 of 3');
    fireEvent.click(button('Next version'));
    expect(openArtifact).toHaveBeenCalledWith(shown('v3'), 'list');
    fireEvent.click(button('Previous version'));
    expect(openArtifact).toHaveBeenLastCalledWith(shown('v1'), 'list');
  });

  it('disables previous on v1 and next on the newest', async () => {
    const { show } = setup([V1, V2], 'v1');
    await screen.findByText('v1 of 2');
    expect(button('Previous version').disabled).toBe(true);
    expect(button('Next version').disabled).toBe(false);
    show('v2');
    expect(button('Previous version').disabled).toBe(false);
    expect(button('Next version').disabled).toBe(true);
  });

  it('hides the stepper for a single version, an unknown asset and a missing list', () => {
    for (const [assets, id] of [
      [[V1], 'v1'],
      [[V1, V2], 'elsewhere'],
      [undefined, 'v1'],
    ] as const) {
      const { unmount } = setup(assets ? [...assets] : undefined, id);
      expect(screen.queryByRole('button', { name: 'Next version' })).toBeNull();
      expect(screen.queryByText(/ of /)).toBeNull();
      unmount();
    }
  });
});

describe('ArtifactPanelView close label', () => {
  it.each([
    ['en', 'list', 'Back to artifacts'],
    ['en', 'chat', 'Close'],
    ['it', 'list', 'Torna agli artefatti'],
    ['it', 'chat', 'Chiudi'],
  ] as const)('%s, opened from the %s: %s', async (lang, from, label) => {
    await i18n.changeLanguage(lang);
    setup([V1], 'v1', from);
    expect(await screen.findByRole('button', { name: label })).toBeTruthy();
    await i18n.changeLanguage('en');
  });
});

describe('ArtifactPanelView following', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  it('moves to a new version when the newest one is shown', async () => {
    const { client, openArtifact } = setup([V1, V2], 'v2', 'list');
    await screen.findByText('v2 of 2');
    await deliver(client, [V1, V2, V3]);
    expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'list');
  });

  it('stays on an older version when a new one arrives', async () => {
    const { client, openArtifact } = setup([V1, V2], 'v1');
    await screen.findByText('v1 of 2');
    await deliver(client, [V1, V2, V3]);
    expect(openArtifact).not.toHaveBeenCalled();
    expect(screen.getByText('v1 of 3')).toBeTruthy();
  });

  it('follows from a duplicate delivery that folded into the newest run', async () => {
    const dup = htmlVersion('v2-again', 3, 'B');
    const { client, openArtifact } = setup([V1, V2, dup], 'v2-again');
    await screen.findByText('v2 of 2');
    await deliver(client, [V1, V2, dup, htmlVersion('v3', 4, 'C')]);
    expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
  });

  it('does not move when an equal delivery repeats the newest', async () => {
    const { client, openArtifact } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    await deliver(client, [V1, V2, htmlVersion('v2-again', 3, 'B')]);
    expect(openArtifact).not.toHaveBeenCalled();
    expect(screen.getByText('v2 of 2')).toBeTruthy();
  });

  it('does not navigate when the list arrives after the first render', async () => {
    const { client, openArtifact } = setup(undefined, 'v2');
    await deliver(client, [V1, V2]);
    await screen.findByText('v2 of 2');
    expect(openArtifact).not.toHaveBeenCalled();
  });

  // Pins that the ref tracks the current slot; the follow's re-run on a new slot, which the ref
  // replaced, was idempotent and is not observable, so this is not its proof.
  it('follows through the slot it holds when the version lands, not an earlier one', async () => {
    const { client, openArtifact, newSlot } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    const current = newSlot('v2');
    await deliver(client, [V1, V2, V3]);
    expect(current).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
    expect(openArtifact).not.toHaveBeenCalled();
  });

  it('a follow after focus went into the frame focuses the view root, not the stepper', async () => {
    const { client, show } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    button('Previous version').focus();
    // Chromium fires no focusin out of the frame, only the window's blur (measured 2026-12-18).
    const frame = screen.getByTitle<HTMLIFrameElement>('artifact frame');
    frame.addEventListener('focusin', (event) => {
      event.stopPropagation();
    });
    frame.focus();
    fireEvent.blur(window);
    await deliver(client, [V1, V2, V3]);
    show('v3');
    await screen.findByTestId('viewer-v3');
    expect(document.activeElement).toBe(document.querySelector('[tabindex="-1"]'));
  });

  it('does not follow after stepping back and a newer version lands', async () => {
    const { client, openArtifact, show } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    show('v1');
    await deliver(client, [V1, V2, V3]);
    expect(openArtifact).not.toHaveBeenCalled();
  });
});
