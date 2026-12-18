import type { ReactNode } from 'react';
import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { SidePanelContext, type SidePanelSlot } from '../../shell/sidePanelContext';
import { htmlVersion } from '../../test/htmlArtifactVersions';
import type { Asset } from '../attachments/types';
import { ArtifactPanelView } from './ArtifactPanelView';
import type { PinsState } from './pins/usePins';

vi.mock('../attachments/api', () => ({ listThreadAssets: vi.fn() }));
vi.mock('./HtmlArtifactViewer', () => import('../../test/htmlArtifactViewerStub'));

const V1 = htmlVersion('v1', 1, 'A');
const V2 = htmlVersion('v2', 2, 'B');
const V3 = htmlVersion('v3', 3, 'C');

const shown = (assetId: string) => ({ assetId, fileName: 'kpi.html', mimeType: 'text/html' });

function setup(assets: Asset[] | undefined, assetId: string, from: 'chat' | 'list' = 'chat') {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Infinity } },
  });
  if (assets !== undefined) client.setQueryData(['assets', 't-1'], assets);
  const openArtifact = vi.fn();
  const draftToComposer = vi.fn();
  // Keeps pins as the shell does while it holds the artifact.
  let kept: PinsState | null = null;
  let slot: SidePanelSlot = {
    shownSession: null,
    openBrowser: vi.fn(),
    autoOpenBrowser: vi.fn(),
    openArtifact,
    draftToComposer,
    pinKeeper: {
      load: (id) => (kept?.assetId === id ? kept : null),
      save: (state) => {
        kept = state;
      },
    },
  };
  const wrapper = ({ children }: { children: ReactNode }) => (
    <SidePanelContext.Provider value={slot}>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </SidePanelContext.Provider>
  );
  const view = (id: string) => (
    <ArtifactPanelView artifact={shown(id)} from={from} conversationId="t-1" onClose={vi.fn()} />
  );
  const utils = render(view(assetId), { wrapper });
  return {
    /** Mounts the view again, as crossing the `lg` breakpoint does. */
    remount: (id: string) => {
      utils.unmount();
      render(view(id), { wrapper });
    },
    client,
    openArtifact,
    draftToComposer,
    show: (id: string) => {
      utils.rerender(view(id));
    },
    /** Gives the view a new slot object, as the shell does when what the slot shows changes. */
    newSlot: (id: string) => {
      slot = { ...slot, openArtifact: vi.fn() };
      utils.rerender(view(id));
      return slot.openArtifact;
    },
    unmount: utils.unmount,
  };
}

// react-query tells its observers on a zero-delay timer: a fake clock runs it inside act.
async function deliver(client: QueryClient, assets: Asset[]) {
  vi.useFakeTimers({ toFake: ['setTimeout'] });
  try {
    await act(async () => {
      client.setQueryData(['assets', 't-1'], assets);
      await vi.advanceTimersByTimeAsync(0);
    });
  } finally {
    vi.useRealTimers();
  }
}

const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });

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

describe('ArtifactPanelView pins', () => {
  beforeEach(async () => {
    await i18n.changeLanguage('en');
  });

  const panelFrame = () => screen.getByTitle<HTMLIFrameElement>('artifact frame');
  const pick = (text: string) => ({
    source: 'aura-annotate',
    type: 'pick',
    kind: 'element',
    selector: '#kpi',
    tag: 'h2',
    text,
    rect: { x: 0, y: 0, width: 100, height: 20 },
  });
  const send = (data: unknown, source: Window | null) => {
    act(() => {
      window.dispatchEvent(new MessageEvent('message', { data, source }));
    });
  };
  const startCommenting = async () => {
    fireEvent.click(await screen.findByRole('button', { name: 'Comment' }));
  };

  it('offers Commenta only on the newest version', async () => {
    const { show } = setup([V1, V2], 'v2');
    expect(await screen.findByRole('button', { name: 'Comment' })).toBeTruthy();
    show('v1');
    expect(screen.queryByRole('button', { name: 'Comment' })).toBeNull();
    expect(screen.getByText('v1 of 2')).toBeTruthy();
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    setup([V1], 'v1');
    expect(await screen.findByRole('button', { name: 'Commenta' })).toBeTruthy();
  });

  it('the newest version renders with annotate=1, an older one without', async () => {
    const { show } = setup([V1, V2], 'v2');
    await screen.findByText('v2 of 2');
    expect(panelFrame().dataset.annotate).toBe('true');
    show('v1');
    expect(panelFrame().dataset.annotate).toBe('false');
    show('elsewhere');
    expect(panelFrame().dataset.annotate).toBe('false');
  });

  it('drops a pick whose source is not the panel frame', async () => {
    setup([V1], 'v1');
    await startCommenting();
    const other = document.createElement('iframe');
    document.body.appendChild(other);
    send(pick('from the chat card'), other.contentWindow);
    send(pick('from the cockpit'), window);
    send(pick('from nowhere'), null);
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();
    other.remove();
  });

  it('a pick from the panel frame adds pin 1', async () => {
    setup([V1], 'v1');
    send(pick('Ordini'), panelFrame().contentWindow);
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();
    await startCommenting();
    const bad = { ...pick('x'), rect: { x: Number.NaN, y: 0, width: 1, height: 1 } };
    send(bad, panelFrame().contentWindow);
    send(pick('Ordini'), panelFrame().contentWindow);
    expect(screen.getByRole('textbox', { name: 'Note for pin 1' })).toBeTruthy();
    expect(screen.getByText('<h2> "Ordini"')).toBeTruthy();
    expect(button('Send to the agent (1)').disabled).toBe(false);
  });

  it('stops at 20 pins', async () => {
    setup([V1], 'v1');
    await startCommenting();
    for (let i = 1; i <= 21; i++) send(pick(`kpi ${String(i)}`), panelFrame().contentWindow);
    expect(screen.getAllByRole('textbox', { name: /^Note for pin / })).toHaveLength(20);
    expect(screen.queryByText('<h2> "kpi 21"')).toBeNull();
    expect(screen.getByRole('status').textContent).toBe('20 pins reached');
  });

  it('sends the mode and the pins again when the frame reloads, and ends on Escape', async () => {
    setup([V1], 'v1');
    await startCommenting();
    send(pick('Ordini'), panelFrame().contentWindow);
    const target = panelFrame().contentWindow;
    if (target === null) throw new Error('frame has no window');
    const posted = vi.spyOn(target, 'postMessage').mockImplementation(() => undefined);
    act(() => {
      panelFrame().dispatchEvent(new Event('load'));
    });
    expect(posted.mock.calls.map(([message]): unknown => message)).toEqual([
      { source: 'aura-annotate', type: 'mode', on: true },
      {
        source: 'aura-annotate',
        type: 'pins',
        pins: [{ n: 1, selector: '#kpi', rect: { x: 0, y: 0, width: 100, height: 20 } }],
      },
    ]);
    send({ source: 'aura-annotate', type: 'end' }, target);
    expect(button('Comment').getAttribute('aria-pressed')).toBe('false');
  });

  it('Escape in comment mode ends it, and is handled so no host closes on it', async () => {
    setup([V1], 'v1');
    await startCommenting();
    expect(button('Comment').getAttribute('aria-pressed')).toBe('true');
    expect(fireEvent.keyDown(button('Comment'), { key: 'Escape' })).toBe(false);
    expect(button('Comment').getAttribute('aria-pressed')).toBe('false');
    // Out of comment mode the key is the host's.
    expect(fireEvent.keyDown(button('Comment'), { key: 'Escape' })).toBe(true);
  });

  it("Invia all'agente puts the packed pins in the composer and clears them", async () => {
    const { draftToComposer } = setup([V1, V2, V3], 'v3');
    await startCommenting();
    send(pick('Ordini'), panelFrame().contentWindow);
    fireEvent.change(screen.getByRole('textbox', { name: 'Note for pin 1' }), {
      target: { value: 'più piccolo' },
    });
    fireEvent.click(button('Send to the agent (1)'));

    expect(draftToComposer).toHaveBeenCalledOnce();
    expect(draftToComposer).toHaveBeenCalledWith(
      [
        'Pinned comments on kpi.html, version 3 of 3.',
        'Delivered file: /workspace/kpi.html. Change its source, rebuild, and send_file the same path.',
        '',
        'Comment 1',
        'Target: <h2> "Ordini"',
        'Selector: #kpi',
        'Note: più piccolo',
      ].join('\n'),
    );
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Send to the agent (1)' })).toBeNull();
    expect(button('Comment').getAttribute('aria-pressed')).toBe('false');

    // Comment mode is off: a pick the frame posts now is dropped.
    send(pick('late'), panelFrame().contentWindow);
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();
    expect(draftToComposer).toHaveBeenCalledOnce();
  });

  it('packs no version line for a single version', async () => {
    const { draftToComposer } = setup([V1], 'v1');
    await startCommenting();
    send(pick('Ordini'), panelFrame().contentWindow);
    fireEvent.click(button('Send to the agent (1)'));
    expect(String(draftToComposer.mock.calls[0]?.[0]).split('\n')[0]).toBe(
      'Pinned comments on kpi.html.',
    );
  });

  it('starts another version with no pins', async () => {
    const { show } = setup([V1, V2], 'v2');
    await startCommenting();
    send(pick('Ordini'), panelFrame().contentWindow);
    expect(screen.getByRole('textbox', { name: 'Note for pin 1' })).toBeTruthy();
    show('v1');
    expect(screen.queryByRole('textbox', { name: 'Note for pin 1' })).toBeNull();
  });

  it('offers no send button outside the shell, where there is no composer', async () => {
    const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
    client.setQueryData(['assets', 't-1'], [V1]);
    render(
      <QueryClientProvider client={client}>
        <ArtifactPanelView
          artifact={shown('v1')}
          from="chat"
          conversationId="t-1"
          onClose={vi.fn()}
        />
      </QueryClientProvider>,
    );
    await startCommenting();
    send(pick('Ordini'), panelFrame().contentWindow);
    expect(screen.getByRole('textbox', { name: 'Note for pin 1' })).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Send to the agent/ })).toBeNull();
  });

  describe('with unsent pins', () => {
    const heldOne = 'You have 1 unsent pin: repeat to discard it.';
    const pinOne = async () => {
      await startCommenting();
      send(pick('Ordini'), panelFrame().contentWindow);
    };

    it('does not follow a new version while pins are unsent and offers it', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      await deliver(client, [V1, V2, V3]);
      expect(openArtifact).not.toHaveBeenCalled();
      expect(screen.getByText('v2 of 3')).toBeTruthy();
      fireEvent.click(button('v3 available'));
      expect(openArtifact).not.toHaveBeenCalled();
      expect(screen.getByText(heldOne)).toBeTruthy();
      fireEvent.click(button('v3 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
    });

    it('offers the newest of two new versions', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      await deliver(client, [V1, V2, V3]);
      await deliver(client, [V1, V2, V3, htmlVersion('v4', 4, 'D')]);
      fireEvent.click(button('v4 available'));
      fireEvent.click(button('v4 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v4'), 'chat');
    });

    it('keeps the frame and its markers when newer versions land, until the pins are sent', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      const before = panelFrame();
      await deliver(client, [V1, V2, V3]);
      await deliver(client, [V1, V2, V3, htmlVersion('v4', 4, 'D')]);
      expect(panelFrame()).toBe(before);
      expect(before.dataset.annotate).toBe('true');
      // Only the newest takes pins: comment mode ends, and "Comment" is not offered.
      expect(screen.queryByRole('button', { name: 'Comment' })).toBeNull();
      send(pick('late'), before.contentWindow);
      expect(screen.queryByRole('textbox', { name: 'Note for pin 2' })).toBeNull();

      // Sent, the held-back version keeps its picker: a reload would drop the artifact's state.
      fireEvent.click(button('Send to the agent (1)'));
      expect(before.dataset.annotate).toBe('true');
      fireEvent.click(button('v4 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v4'), 'chat');
    });

    it('keeps the offer and the frame once the last pin is removed while a newer version waits', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      await deliver(client, [V1, V2, V3]);
      fireEvent.click(button('Remove pin 1'));
      expect(panelFrame().dataset.annotate).toBe('true');
      expect(openArtifact).not.toHaveBeenCalled();
      fireEvent.click(button('v3 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
    });

    it('offers nothing on a version that was not held back, though it was once the newest', async () => {
      const { client, show } = setup([V1, V2], 'v2');
      await screen.findByText('v2 of 2');
      show('v1');
      await deliver(client, [V1, V2, V3]);
      show('v2');
      expect(screen.getByText('v2 of 3')).toBeTruthy();
      expect(screen.queryByRole('button', { name: 'v3 available' })).toBeNull();
    });

    it('a remounted view finds its pins, and a held-back version its markers and offer', async () => {
      const { client, remount } = setup([V1, V2], 'v2');
      await pinOne();
      fireEvent.change(screen.getByRole('textbox', { name: 'Note for pin 1' }), {
        target: { value: 'più piccolo' },
      });
      await deliver(client, [V1, V2, V3]);
      remount('v2');
      expect(
        screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Note for pin 1' }).value,
      ).toBe('più piccolo');
      expect(panelFrame().dataset.annotate).toBe('true');
      expect(button('v3 available')).toBeTruthy();
    });

    it('follows a new version when no pin is unsent', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      fireEvent.click(button('Remove pin 1'));
      await deliver(client, [V1, V2, V3]);
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
    });

    it('holds a step with unsent pins once', async () => {
      const { openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      fireEvent.click(button('Previous version'));
      expect(openArtifact).not.toHaveBeenCalled();
      expect(screen.getByText(heldOne)).toBeTruthy();
      fireEvent.click(button('Previous version'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v1'), 'chat');
    });

    it('does not hold a step once the last pin is removed', async () => {
      const { openArtifact } = setup([V1, V2], 'v2');
      await pinOne();
      fireEvent.click(button('Previous version'));
      fireEvent.click(button('Remove pin 1'));
      expect(screen.queryByText(heldOne)).toBeNull();
      fireEvent.click(button('Previous version'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v1'), 'chat');
    });

    it('never holds on an older version', async () => {
      const { openArtifact } = setup([V1, V2], 'v1');
      await screen.findByText('v1 of 2');
      fireEvent.click(button('Next version'));
      expect(openArtifact).toHaveBeenCalledOnce();
    });

    it.each([
      ['en', 1, 'Comment', 'Previous version', heldOne],
      ['en', 3, 'Comment', 'Previous version', 'You have 3 unsent pins: repeat to discard them.'],
      ['it', 1, 'Commenta', 'Versione precedente', 'Hai 1 pin non inviato: ripeti per scartarlo.'],
      ['it', 3, 'Commenta', 'Versione precedente', 'Hai 3 pin non inviati: ripeti per scartarli.'],
    ])('tells the operator in %s with %i pins', async (lang, count, comment, previous, line) => {
      await i18n.changeLanguage(lang);
      setup([V1, V2], 'v2');
      fireEvent.click(await screen.findByRole('button', { name: comment }));
      for (let i = 0; i < count; i++) send(pick(String(i)), panelFrame().contentWindow);
      fireEvent.click(button(previous));
      expect(screen.getByText(line)).toBeTruthy();
    });
  });
});
