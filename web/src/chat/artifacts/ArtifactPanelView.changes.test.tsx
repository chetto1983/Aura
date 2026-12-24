import { act, fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { button, deliver, setup, shown, V1, V2, V3 } from '../../test/artifactPanel';
import { htmlVersion } from '../../test/htmlArtifactVersions';
import { mediaQueryList } from '../../test/mediaQuery';
import { ArtifactPanelView } from './ArtifactPanelView';

vi.mock('../attachments/api', () => ({ listThreadAssets: vi.fn() }));
vi.mock('./HtmlArtifactViewer', () => import('../../test/htmlArtifactViewerStub'));

beforeEach(() => {
  localStorage.clear();
});

describe('ArtifactPanelView changes', () => {
  let phone = false;
  beforeEach(async () => {
    phone = false;
    window.matchMedia = (query: string) => mediaQueryList(query, phone);
    await i18n.changeLanguage('en');
  });

  const panelFrame = () => screen.getByTitle<HTMLIFrameElement>('artifact frame');
  const rect = { x: 0, y: 0, width: 100, height: 20 };
  const pick = (text: string) => ({
    source: 'aura-annotate',
    type: 'pick',
    kind: 'element',
    selector: '#kpi',
    tag: 'h2',
    text,
    rect,
  });
  const send = (data: unknown, source: Window | null = panelFrame().contentWindow) => {
    act(() => {
      window.dispatchEvent(new MessageEvent('message', { data, source }));
    });
  };
  const place = (n: number) => {
    send({ source: 'aura-annotate', type: 'at', n, rect });
  };
  const startChanging = async () => {
    fireEvent.click(await screen.findByRole('button', { name: 'Change' }));
  };
  /** Points at a part, as the picker reports it, and says where it is. */
  const point = (text: string, n: number) => {
    send(pick(text));
    place(n);
  };
  const box = (text: string) =>
    screen.queryByRole('textbox', { name: `Change to Title “${text}”` });
  const pageBox = () => screen.queryByRole('textbox', { name: 'Change to the whole page' });
  const must = (element: HTMLElement | null | undefined): HTMLElement => {
    if (element === null || element === undefined) throw new Error('not on screen');
    return element;
  };
  const write = (field: HTMLElement | null, value: string) => {
    fireEvent.change(must(field), { target: { value } });
  };
  const row = (text: string) =>
    screen.queryByRole('button', { name: new RegExp(`Title “${text}”`) });

  it('offers Change only on the newest version', async () => {
    const { show } = setup([V1, V2], 'v2');
    expect(await screen.findByRole('button', { name: 'Change' })).toBeTruthy();
    show('v1');
    expect(screen.queryByRole('button', { name: 'Change' })).toBeNull();
    expect(screen.getByText('v1 of 2')).toBeTruthy();
  });

  it('speaks Italian', async () => {
    await i18n.changeLanguage('it');
    setup([V1], 'v1');
    fireEvent.click(await screen.findByRole('button', { name: 'Modifica' }));
    expect(
      screen.getByPlaceholderText('Descrivi una modifica, o indica un punto della pagina'),
    ).toBeTruthy();
    point('Ordini', 1);
    expect(screen.getByRole('group', { name: 'Titolo «Ordini»' })).toBeTruthy();
    expect(screen.getByPlaceholderText('Cosa cambio qui?')).toBeTruthy();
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
    await startChanging();
    const other = document.createElement('iframe');
    document.body.appendChild(other);
    for (const source of [other.contentWindow, window, null]) {
      send(pick('from elsewhere'), source);
      place(1);
    }
    expect(box('from elsewhere')).toBeNull();
    other.remove();
  });

  it('opens a box beside the part, named in words, ready to write in', async () => {
    setup([V1], 'v1');
    send(pick('Ordini'));
    place(1);
    expect(box('Ordini')).toBeNull();
    await startChanging();
    send({ ...pick('x'), rect: { x: Number.NaN, y: 0, width: 1, height: 1 } });
    expect(screen.queryByRole('group')).toBeNull();
    point('Ordini', 1);
    expect(document.activeElement).toBe(box('Ordini'));
    expect(screen.queryByText(/h2|#kpi/)).toBeNull();
    // The box for the whole page stays under it.
    expect(pageBox()).toBeTruthy();
    for (const arrow of screen.getAllByRole<HTMLButtonElement>('button', { name: /^Send/ })) {
      expect(arrow.disabled).toBe(true);
    }
  });

  it('a pin that the frame does not know is where nothing opens', async () => {
    setup([V1], 'v1');
    await startChanging();
    send({ source: 'aura-annotate', type: 'open', n: 7 });
    place(7);
    expect(screen.queryByRole('group')).toBeNull();
  });

  it('keeps a written box as a row when another part is pointed at, and drops an empty one', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'più piccolo');
    point('Resi', 2);
    expect(row('Ordini')?.textContent).toContain('più piccolo');
    expect(box('Resi')).toBeTruthy();
    point('Clienti', 2);
    expect(row('Resi')).toBeNull();
    expect(box('Clienti')).toBeTruthy();

    // Its row opens it again, and the empty one goes.
    fireEvent.click(must(row('Ordini')));
    place(1);
    expect((box('Ordini') as HTMLTextAreaElement).value).toBe('più piccolo');
    expect(row('Clienti')).toBeNull();
  });

  it('a press on a marker opens its box, and on the open one closes it', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    send({ source: 'aura-annotate', type: 'open', n: 1 });
    expect(box('Ordini')).toBeNull();
    send({ source: 'aura-annotate', type: 'open', n: 1 });
    place(1);
    expect(box('Ordini')).toBeTruthy();
  });

  it('on a phone the open box takes the place of the page box, wherever the part is', async () => {
    phone = true;
    setup([V1], 'v1');
    await startChanging();
    expect(pageBox()).toBeTruthy();
    send(pick('Ordini'));
    expect(document.activeElement).toBe(box('Ordini'));
    expect(pageBox()).toBeNull();
  });

  it('stops at 20 changes', async () => {
    setup([V1], 'v1');
    await startChanging();
    for (let i = 1; i <= 21; i++) {
      point(`kpi ${String(i)}`, i);
      if (i <= 20) write(box(`kpi ${String(i)}`), 'x');
    }
    expect(screen.getAllByRole('button', { name: /^Remove change / })).toHaveLength(20);
    expect(box('kpi 21')).toBeNull();
    expect(screen.getByRole('status').textContent).toContain('20 changes');
  });

  it('sends the mode and the pins again when the frame reloads', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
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
        pins: [{ n: 1, selector: '#kpi', rect }],
        active: 1,
      },
    ]);
  });

  it.each([
    [
      'in the frame',
      () => {
        send({ source: 'aura-annotate', type: 'end' });
      },
    ],
    [
      'in the cockpit',
      () => {
        // Handled, so no host closes on it.
        expect(fireEvent.keyDown(button('Change'), { key: 'Escape' })).toBe(false);
      },
    ],
  ])('Escape %s closes the box, then ends the changes', async (_, escape) => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    escape();
    expect(box('Ordini')).toBeNull();
    expect(button('Change').getAttribute('aria-pressed')).toBe('true');
    escape();
    expect(button('Change').getAttribute('aria-pressed')).toBe('false');
    expect(pageBox()).toBeNull();
    // Then the key is the host's.
    expect(fireEvent.keyDown(button('Change'), { key: 'Escape' })).toBe(true);
  });

  it('Escape in the open box leaves the focus where the next Escape is heard', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    fireEvent.keyDown(must(box('Ordini')), { key: 'Escape' });
    expect(document.activeElement).not.toBe(document.body);
    fireEvent.keyDown(must(document.activeElement as HTMLElement | null), { key: 'Escape' });
    expect(button('Change').getAttribute('aria-pressed')).toBe('false');
  });

  it('sends every change as one message of the chat, and clears them', async () => {
    const { sendToChat } = setup([V1, V2, V3], 'v3');
    await startChanging();
    write(pageBox(), 'più spazio');
    point('Ordini', 1);
    write(box('Ordini'), 'più piccolo');
    point('Vuoto', 2);
    const arrows = screen.getAllByRole('button', { name: 'Send 2 changes' });
    expect(arrows).toHaveLength(2);
    fireEvent.click(must(arrows[0]));

    expect(sendToChat).toHaveBeenCalledExactlyOnceWith(
      [
        'Pinned comments on kpi.html, version 3 of 3.',
        'Delivered file: /workspace/kpi.html. Change its source, rebuild, and send_file the same path.',
        '',
        'Comment on the whole page',
        'Note: più spazio',
        '',
        'Comment 1',
        'Target: <h2> "Ordini"',
        'Selector: #kpi',
        'Note: più piccolo',
      ].join('\n'),
      expect.any(Function),
    );
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(button('Change').getAttribute('aria-pressed')).toBe('false');

    // The mode is off: a pick the frame posts now is dropped.
    point('late', 1);
    expect(screen.queryByRole('textbox')).toBeNull();
  });

  it('Enter sends, Shift+Enter does not, and neither does an empty box', async () => {
    const { sendToChat } = setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    const field = must(box('Ordini'));
    fireEvent.keyDown(field, { key: 'Enter' });
    write(field, 'blu');
    fireEvent.keyDown(field, { key: 'Enter', shiftKey: true });
    expect(sendToChat).not.toHaveBeenCalled();
    fireEvent.keyDown(field, { key: 'Enter' });
    expect(sendToChat).toHaveBeenCalledOnce();
    expect(sendToChat.mock.calls[0]?.[0].split('\n')[0]).toBe('Pinned comments on kpi.html.');
  });

  it('keeps everything and says why when the chat takes nothing', async () => {
    const { sendToChat } = setup([V1], 'v1');
    sendToChat.mockReturnValueOnce(false);
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    fireEvent.keyDown(must(box('Ordini')), { key: 'Enter' });
    expect(screen.getByRole('alert').textContent).toMatch(/chat/);
    expect((box('Ordini') as HTMLTextAreaElement).value).toBe('blu');
    fireEvent.keyDown(must(box('Ordini')), { key: 'Enter' });
    expect(sendToChat).toHaveBeenCalledTimes(2);
    expect(screen.queryByRole('alert')).toBeNull();
  });

  it('takes them back, numbered before any written since, when the chat could not deliver', async () => {
    const { sendToChat } = setup([V1], 'v1');
    await startChanging();
    write(pageBox(), 'più spazio');
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    fireEvent.keyDown(must(box('Ordini')), { key: 'Enter' });
    expect(screen.queryByRole('textbox')).toBeNull();

    await startChanging();
    point('Resi', 1);
    write(box('Resi'), 'rosso');
    point('Clienti', 2);
    act(() => {
      sendToChat.mock.calls[0]?.[1]();
    });
    place(3);
    // The box being written in stays, under its new number.
    expect(box('Clienti')).toBeTruthy();
    expect(button('Remove change 3')).toBeTruthy();
    fireEvent.click(button('Remove change 3'));
    expect(screen.getByRole('alert').textContent).toMatch(/chat/);
    expect(screen.getAllByRole('listitem').map((item) => item.textContent)).toEqual([
      '1Title “Ordini”blu',
      '2Title “Resi”rosso',
    ]);
    expect((pageBox() as HTMLTextAreaElement).value).toBe('più spazio');
  });

  it('finds them on the next opening when no panel was there to take them back', async () => {
    const { sendToChat, unmount } = setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    fireEvent.keyDown(must(box('Ordini')), { key: 'Enter' });
    unmount();
    sendToChat.mock.calls[0]?.[1]();
    setup([V1], 'v1');
    await screen.findByRole('button', { name: 'Change' });
    expect(row('Ordini')?.textContent).toContain('blu');
  });

  it('keeps the focus in the panel when what held it goes', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    fireEvent.click(must(pageBox()));
    act(() => {
      must(pageBox()).focus();
    });
    fireEvent.keyDown(must(pageBox()), { key: 'Enter' });
    expect(document.activeElement).not.toBe(document.body);
  });

  it('leaves Escape to the keyboard while it composes a word', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    fireEvent.keyDown(must(box('Ordini')), { key: 'Escape', isComposing: true });
    expect(box('Ordini')).toBeTruthy();
  });

  it('starts another version with no changes, and finds them again on the way back', async () => {
    const { show } = setup([V1, V2], 'v2');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    write(pageBox(), 'più spazio');
    show('v1');
    expect(screen.queryByRole('textbox')).toBeNull();
    expect(row('Ordini')).toBeNull();
    show('v2');
    expect(row('Ordini')).toBeTruthy();
    expect((pageBox() as HTMLTextAreaElement).value).toBe('più spazio');
    expect(button('Change').getAttribute('aria-pressed')).toBe('false');
  });

  it.each([
    ['sent', 'Send the change'],
    ['removed', 'Remove change 1'],
  ])('does not bring back a change that was %s', async (_, press) => {
    const { remount } = setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    fireEvent.click(must(screen.getAllByRole('button', { name: press })[0]));
    remount('v1');
    await screen.findByRole('button', { name: 'Change' });
    expect(row('Ordini')).toBeNull();
  });

  it('a number used again starts with no words', async () => {
    setup([V1], 'v1');
    await startChanging();
    point('Ordini', 1);
    write(box('Ordini'), 'blu');
    fireEvent.click(button('Remove change 1'));
    point('Resi', 1);
    expect((box('Resi') as HTMLTextAreaElement).value).toBe('');
  });

  it('reads what the pins of the version before left', async () => {
    const picks = [{ kind: 'element', selector: '#kpi', tag: 'h2', text: 'Ordini', rect, n: 3 }];
    localStorage.setItem(
      'aura.unsent.pins.v1',
      JSON.stringify({ assetId: 'v1', picks, next: 4, notes: { 3: 'blu' } }),
    );
    setup([V1], 'v1');
    await screen.findByRole('button', { name: 'Change' });
    expect(row('Ordini')?.textContent).toContain('blu');
    expect(row('Ordini')?.textContent).toContain('3');
  });

  it('drops the pins with no words the version before left', async () => {
    const picks = [{ kind: 'element', selector: '#kpi', tag: 'h2', text: 'Ordini', rect, n: 1 }];
    localStorage.setItem('aura.unsent.pins.v1', JSON.stringify({ picks, next: 2, notes: {} }));
    setup([V1], 'v1');
    await screen.findByRole('button', { name: 'Change' });
    expect(row('Ordini')).toBeNull();
  });

  it.each(['{', '[]', '{"picks":3,"next":1,"notes":{}}', '{"picks":[],"notes":null}', 'null'])(
    'starts with none when what was kept is %s',
    async (kept) => {
      localStorage.setItem('aura.unsent.pins.v1', kept);
      setup([V1], 'v1');
      await startChanging();
      point('Ordini', 1);
      expect(box('Ordini')).toBeTruthy();
    },
  );

  it('offers no arrow outside the shell, where there is no chat', async () => {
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
    await startChanging();
    point('Ordini', 1);
    expect(box('Ordini')).toBeTruthy();
    expect(screen.queryByRole('button', { name: /^Send/ })).toBeNull();
  });

  describe('with something unsent', () => {
    const changeOne = async () => {
      await startChanging();
      point('Ordini', 1);
      write(box('Ordini'), 'più piccolo');
    };

    it('does not follow a new version, and offers it', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await changeOne();
      await deliver(client, [V1, V2, V3]);
      expect(openArtifact).not.toHaveBeenCalled();
      expect(screen.getByText('v2 of 3')).toBeTruthy();
      // The box stays open under the hand that writes in it.
      expect(box('Ordini')).toBeTruthy();
      fireEvent.click(button('v3 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
    });

    it.each([
      [
        'a box just opened',
        () => {
          point('Ordini', 1);
        },
      ],
      [
        'a note on the page',
        () => {
          write(pageBox(), 'più spazio');
        },
      ],
    ])('holds the version for %s too', async (_, act_) => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await startChanging();
      act_();
      await deliver(client, [V1, V2, V3]);
      expect(openArtifact).not.toHaveBeenCalled();
      expect(button('v3 available')).toBeTruthy();
    });

    it('offers the newest of two new versions', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await changeOne();
      await deliver(client, [V1, V2, V3]);
      await deliver(client, [V1, V2, V3, htmlVersion('v4', 4, 'D')]);
      fireEvent.click(button('v4 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v4'), 'chat');
    });

    it('keeps the frame when newer versions land, until they are sent', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await changeOne();
      const before = panelFrame();
      await deliver(client, [V1, V2, V3]);
      await deliver(client, [V1, V2, V3, htmlVersion('v4', 4, 'D')]);
      expect(panelFrame()).toBe(before);
      expect(before.dataset.annotate).toBe('true');
      // Only the newest takes changes: the mode ends, and "Change" is not offered.
      expect(screen.queryByRole('button', { name: 'Change' })).toBeNull();
      send(pick('late'));
      expect(box('late')).toBeNull();

      // Sent, the held-back version keeps its picker: a reload would drop the artifact's state.
      fireEvent.click(must(screen.getAllByRole('button', { name: 'Send the change' })[0]));
      expect(before.dataset.annotate).toBe('true');
      fireEvent.click(button('v4 available'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v4'), 'chat');
    });

    it('keeps the offer and the frame once the last change is removed', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await changeOne();
      await deliver(client, [V1, V2, V3]);
      fireEvent.click(button('Remove change 1'));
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

    it('a remounted view finds its changes, and a held-back version its offer', async () => {
      const { client, remount } = setup([V1, V2], 'v2');
      await changeOne();
      await deliver(client, [V1, V2, V3]);
      remount('v2');
      expect(row('Ordini')?.textContent).toContain('più piccolo');
      expect(panelFrame().dataset.annotate).toBe('true');
      expect(button('v3 available')).toBeTruthy();
    });

    it('follows a new version when nothing is unsent', async () => {
      const { client, openArtifact } = setup([V1, V2], 'v2');
      await changeOne();
      fireEvent.click(button('Remove change 1'));
      await deliver(client, [V1, V2, V3]);
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v3'), 'chat');
    });

    it('steps to another version at once: the changes stay with this one', async () => {
      const { openArtifact } = setup([V1, V2], 'v2');
      await changeOne();
      fireEvent.click(button('Previous version'));
      expect(openArtifact).toHaveBeenCalledExactlyOnceWith(shown('v1'), 'chat');
    });
  });
});
