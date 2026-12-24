import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { fireEvent } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { PIN_CAPS } from './pinProtocol';

// The picker the render route embeds (//go:embed), run as the browser runs it: evaluated inside
// a child frame, so window.parent is the panel's window.
const PICKER = readFileSync(
  join(process.cwd(), '..', 'internal', 'agui', 'artifact_picker.js'),
  'utf8',
);

type FrameWindow = Window & typeof globalThis & { eval: (source: string) => unknown };

const frames: HTMLIFrameElement[] = [];

function frame(): FrameWindow {
  const iframe = document.createElement('iframe');
  document.body.appendChild(iframe);
  frames.push(iframe);
  return iframe.contentWindow as FrameWindow;
}

function loadPicker(body: string, times = 1) {
  const win = frame();
  win.document.body.innerHTML = body;
  const post = vi.spyOn(win.parent, 'postMessage').mockImplementation(() => undefined);
  // jsdom implements no window focus and logs that it does not.
  const focus = vi.spyOn(win, 'focus').mockImplementation(() => undefined);
  // Nor any layout, so nothing to scroll.
  const scrolled = vi.fn();
  win.Element.prototype.scrollIntoView = function (options) {
    scrolled(this.id, options);
  };
  for (let i = 0; i < times; i++) win.eval(PICKER);
  const doc = win.document;
  return {
    doc,
    scrolled,
    byId: (id: string) => {
      const el = doc.getElementById(id);
      if (el === null) throw new Error(`#${id} missing`);
      return el;
    },
    fromPanel: (data: object, source: Window = win.parent) =>
      win.dispatchEvent(
        new win.MessageEvent('message', { data: { source: 'aura-annotate', ...data }, source }),
      ),
    posted: () => post.mock.calls.map(([message]) => message as Record<string, unknown>),
    post,
    focus,
  };
}

afterEach(() => {
  for (const iframe of frames.splice(0)) iframe.remove();
  vi.restoreAllMocks();
});

describe('the artifact picker', () => {
  it('does nothing until mode on', () => {
    const { byId, posted } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const own = vi.fn();
    byId('kpi').addEventListener('click', own);
    fireEvent.click(byId('kpi'));
    expect(own).toHaveBeenCalledOnce();
    expect(posted()).toEqual([]);
  });

  it('picks the clicked element', () => {
    const { byId, fromPanel, posted, post } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const own = vi.fn();
    byId('kpi').addEventListener('click', own);
    fromPanel({ type: 'mode', on: true });
    fireEvent.click(byId('kpi'));
    expect(own).not.toHaveBeenCalled();
    expect(posted()).toEqual([
      expect.objectContaining({
        source: 'aura-annotate',
        type: 'pick',
        kind: 'element',
        selector: '#kpi',
        tag: 'h2',
        text: 'Ordini',
        rect: { x: 0, y: 0, width: 0, height: 0 },
      }),
    ]);
    expect(post.mock.calls[0]?.[1]).toBe('*');
  });

  it('builds a path for an element without an id and collapses its text', () => {
    const { doc, fromPanel, posted } = loadPicker(
      '<main><section class="card wide extra"><p>one</p><p>  two\n  lines  </p></section></main>',
    );
    fromPanel({ type: 'mode', on: true });
    const second = doc.querySelectorAll('p')[1];
    if (second === undefined) throw new Error('fixture');
    fireEvent.click(second);
    const [pick] = posted();
    expect(pick).toMatchObject({ tag: 'p', text: 'two lines' });
    expect(doc.querySelector(String(pick?.selector))).toBe(second);
  });

  it('clips a megabyte of text to the panel cap', () => {
    const { byId, fromPanel, posted } = loadPicker(`<p id="long">${'a'.repeat(1 << 20)}</p>`);
    fromPanel({ type: 'mode', on: true });
    fireEvent.click(byId('long'));
    expect(posted()[0]?.text).toBe(`${'a'.repeat(PIN_CAPS.text - 1)}…`);
  });

  it('never sends the value of a form control', () => {
    const { byId, fromPanel, posted } = loadPicker(
      '<form id="f"><input id="pw" type="password" value="s3cret" placeholder="PIN">' +
        '<textarea>s3cret note</textarea><select><option>s3cret option</option></select>' +
        '<div data-secret>s3cret div</div><span>Accedi</span></form>',
    );
    (byId('pw') as HTMLInputElement).value = 's3cret typed';
    fromPanel({ type: 'mode', on: true });
    fireEvent.click(byId('pw'));
    fireEvent.click(byId('f'));
    const [field, form] = posted();
    expect(field).toMatchObject({ tag: 'input', text: 'PIN' });
    expect(form).toMatchObject({ tag: 'form', text: 'Accedi' });
    expect(JSON.stringify(posted())).not.toContain('s3cret');
  });

  it('a drag past 8px picks an area', () => {
    const { byId, fromPanel, posted, focus } = loadPicker('<div id="chart">chart</div>');
    fromPanel({ type: 'mode', on: true });
    const chart = byId('chart');
    fireEvent.mouseDown(chart, { button: 0, clientX: 10, clientY: 10 });
    // preventDefault on mousedown keeps focus where it was: the frame takes it, for Escape.
    expect(focus).toHaveBeenCalled();
    fireEvent.mouseMove(chart, { clientX: 40, clientY: 30 });
    fireEvent.mouseUp(chart, { button: 0, clientX: 40, clientY: 30 });
    // The click a browser fires after the drag is not a second pick.
    fireEvent.click(chart);
    expect(posted()).toEqual([
      {
        source: 'aura-annotate',
        type: 'pick',
        kind: 'area',
        rect: { x: 10, y: 10, width: 30, height: 20 },
      },
    ]);

    fireEvent.mouseDown(chart, { button: 0, clientX: 10, clientY: 10 });
    fireEvent.mouseUp(chart, { button: 0, clientX: 18, clientY: 18 });
    fireEvent.click(chart);
    expect(posted()[1]).toMatchObject({ kind: 'element', selector: '#chart' });
  });

  it('Escape says so and leaves the mode to the panel', () => {
    const { byId, doc, fromPanel, posted } = loadPicker('<h2 id="kpi">Ordini</h2>');
    fromPanel({ type: 'mode', on: true });
    fireEvent.keyDown(doc.body, { key: 'Escape' });
    expect(posted()).toEqual([{ source: 'aura-annotate', type: 'end' }]);
    fireEvent.click(byId('kpi'));
    expect(posted()[1]).toMatchObject({ type: 'pick', selector: '#kpi' });

    const own = vi.fn();
    byId('kpi').addEventListener('click', own);
    fromPanel({ type: 'mode', on: false });
    fireEvent.click(byId('kpi'));
    expect(own).toHaveBeenCalledOnce();
    expect(posted()).toHaveLength(2);
  });

  it('says where the open pin is, again as the page scrolls, and nothing of the others', () => {
    const { byId, doc, fromPanel, posted } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const box = vi.spyOn(byId('kpi'), 'getBoundingClientRect');
    const boxAt = (y: number) => ({ left: 10, top: y, width: 50, height: 20 }) as DOMRect;
    box.mockReturnValue(boxAt(100));
    // The picker reads through the prototype, which a page's own names cannot reach.
    const proto = vi
      .spyOn(
        (doc.defaultView as unknown as { Element: typeof Element }).Element.prototype,
        'getBoundingClientRect',
      )
      .mockReturnValue(boxAt(100));
    const rect = { x: 10, y: 100, width: 50, height: 20 };
    const pins = [
      { n: 1, selector: '#kpi', rect },
      { n: 2, rect },
    ];
    fromPanel({ type: 'pins', pins, active: 1 });
    expect(posted()).toEqual([{ source: 'aura-annotate', type: 'at', n: 1, rect }]);
    proto.mockReturnValue(boxAt(40));
    fireEvent.scroll(doc);
    expect(posted()[1]).toEqual({
      source: 'aura-annotate',
      type: 'at',
      n: 1,
      rect: { ...rect, y: 40 },
    });
    fromPanel({ type: 'pins', pins, active: null });
    fireEvent.scroll(doc);
    expect(posted()).toHaveLength(2);
  });

  it('takes a number used again for another part, not for the one that had it', () => {
    const { byId, doc, fromPanel, posted } = loadPicker('<h2 id="a">A</h2><h2 id="b">B</h2>');
    const proto = (doc.defaultView as unknown as { Element: typeof Element }).Element.prototype;
    vi.spyOn(proto, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      return { left: 10, top: this === byId('b') ? 300 : 10, width: 50, height: 20 } as DOMRect;
    });
    const rectAt = (y: number) => ({ x: 10, y, width: 50, height: 20 });
    fromPanel({ type: 'pins', pins: [{ n: 1, selector: '#a', rect: rectAt(10) }], active: 1 });
    fromPanel({ type: 'pins', pins: [{ n: 1, selector: '#b', rect: rectAt(300) }], active: 1 });
    expect(posted().map((message) => message.rect)).toEqual([rectAt(10), rectAt(300)]);
    // The same for an area, which has no selector to tell it by.
    fromPanel({ type: 'pins', pins: [{ n: 1, rect: rectAt(120) }], active: 1 });
    expect(posted()[2]?.rect).toEqual(rectAt(120));
  });

  it('gives a mouse the marker itself, and a finger the room around it', () => {
    const { byId, fromPanel, posted } = loadPicker('<div id="chart">chart</div>');
    fromPanel({ type: 'pins', pins: [{ n: 1, rect: { x: 100, y: 100, width: 200, height: 80 } }] });
    fromPanel({ type: 'mode', on: true });
    const press = (pointerType: string) => {
      const click = new MouseEvent('click', { bubbles: true, clientX: 110, clientY: 110 });
      fireEvent(byId('chart'), Object.assign(click, { pointerType }));
    };
    press('mouse');
    press('touch');
    expect(posted().map((message) => message.type)).toEqual(['pick', 'open']);
  });

  it('brings the open part back in sight, also when the phone’s keyboard takes the room', () => {
    const { doc, fromPanel, scrolled } = loadPicker('<h2 id="a">A</h2><h2 id="b">B</h2>');
    const rect = { x: 0, y: 0, width: 1, height: 1 };
    const pins = [
      { n: 1, selector: '#a', rect },
      { n: 2, selector: '#b', rect },
      { n: 3, rect },
    ];
    fromPanel({ type: 'pins', pins, active: null });
    fromPanel({ type: 'pins', pins, active: 3 });
    expect(scrolled).not.toHaveBeenCalled();
    fromPanel({ type: 'pins', pins, active: 2 });
    doc.defaultView?.dispatchEvent(new Event('resize'));
    const nearest = { block: 'nearest', inline: 'nearest' };
    expect(scrolled.mock.calls).toEqual([
      ['b', nearest],
      ['b', nearest],
    ]);
  });

  it('a click on a marker opens its pin, the nearest one, and picks nothing', () => {
    const { byId, fromPanel, posted } = loadPicker('<div id="chart">chart</div>');
    const pinAt = (n: number, x: number) => ({ n, rect: { x, y: 100, width: 200, height: 80 } });
    fromPanel({ type: 'pins', pins: [pinAt(1, 100), pinAt(2, 130)] });
    fireEvent.click(byId('chart'), { clientX: 118, clientY: 95 });
    expect(posted()).toEqual([]);
    fromPanel({ type: 'mode', on: true });
    fireEvent.click(byId('chart'), { clientX: 118, clientY: 95 });
    expect(posted()).toEqual([{ source: 'aura-annotate', type: 'open', n: 2 }]);
    fireEvent.click(byId('chart'), { clientX: 200, clientY: 140 });
    expect(posted()[1]).toMatchObject({ type: 'pick', selector: '#chart' });
  });

  it('ignores messages not from window.parent', () => {
    const { byId, fromPanel, posted } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const own = vi.fn();
    byId('kpi').addEventListener('click', own);
    const frameWindow = byId('kpi').ownerDocument.defaultView;
    if (frameWindow === null) throw new Error('fixture');
    fromPanel({ type: 'mode', on: true }, frameWindow);
    fromPanel({ type: 'mode', on: true }, frame());
    fromPanel(
      { type: 'pins', pins: [{ n: 1, rect: { x: 0, y: 0, width: 1, height: 1 } }] },
      frameWindow,
    );
    fireEvent.click(byId('kpi'));
    expect(own).toHaveBeenCalledOnce();
    expect(posted()).toEqual([]);
    expect(byId('kpi').ownerDocument.querySelector('aura-annotate')).toBeNull();
  });

  it('draws one numbered marker per pin it is sent', () => {
    const { byId, doc, fromPanel } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const rect = { x: 5, y: 5, width: 50, height: 20 };
    fromPanel({
      type: 'pins',
      pins: [
        { n: 1, selector: '#kpi', rect },
        { n: 3, rect },
        { n: 4, selector: '>>>not a selector', rect },
        { n: 'x', rect },
        { n: 5, rect: { ...rect, x: Infinity } },
        null,
      ],
    });
    const host = doc.querySelector('aura-annotate');
    const markers = host?.shadowRoot?.querySelectorAll('[data-annotate-marker]') ?? [];
    expect(Array.from(markers, (marker) => marker.textContent)).toEqual(['1', '3', '4']);
    expect(byId('kpi').textContent).toBe('Ordini');

    fromPanel({ type: 'pins', pins: [] });
    expect(doc.querySelector('aura-annotate')).toBeNull();
  });

  it('stands a marker clear of the part’s first letters, and inside the window', () => {
    const { doc, fromPanel } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const size = { width: 50, height: 20 };
    fromPanel({
      type: 'pins',
      pins: [
        { n: 1, rect: { x: 100, y: 100, ...size } },
        { n: 2, rect: { x: 0, y: 3, ...size } },
        { n: 3, rect: { x: 100, y: -300, ...size } },
      ],
    });
    const markers = doc
      .querySelector('aura-annotate')
      ?.shadowRoot?.querySelectorAll<HTMLElement>('[data-annotate-marker]');
    // From the inside of the part's outline, 2 px wide; a marker is 22 px across.
    expect(Array.from(markers ?? [], ({ style }) => [style.left, style.top])).toEqual([
      ['-20px', '-20px'],
      ['-2px', '-5px'],
      ['-20px', '-13px'],
    ]);
  });

  it('draws no more markers than the panel keeps pins', () => {
    const { doc, fromPanel } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const rect = { x: 5, y: 5, width: 50, height: 20 };
    fromPanel({
      type: 'pins',
      pins: Array.from({ length: PIN_CAPS.pins + 1 }, (_, i) => ({ n: i + 1, rect })),
    });
    const markers = doc
      .querySelector('aura-annotate')
      ?.shadowRoot?.querySelectorAll('[data-annotate-marker]');
    expect(markers).toHaveLength(PIN_CAPS.pins);
  });

  it('gives each mark in repeated chart cards a selector that finds that mark', () => {
    const card =
      '<section class="rounded-xl"><h3>Ordini</h3><div class="mt-2 h-40"><svg><g class="bars">' +
      '<g><rect></rect><rect></rect><polygon></polygon></g></g></svg></div></section>';
    const { doc, fromPanel, posted } = loadPicker(`<main>${card.repeat(3)}</main>`);
    fromPanel({ type: 'mode', on: true });
    const marks = [...doc.querySelectorAll('rect'), ...doc.querySelectorAll('polygon')];
    for (const mark of marks) fireEvent.click(mark);
    const selectors = posted().map((pick) => pick.selector);
    expect(selectors).toHaveLength(marks.length);
    selectors.forEach((selector, i) => {
      expect(typeof selector).toBe('string');
      expect(String(selector).length).toBeLessThanOrEqual(PIN_CAPS.selector);
      expect(Array.from(doc.querySelectorAll(String(selector)))).toEqual([marks[i]]);
    });
  });

  it('names the first of several identical cards apart from the others', () => {
    const card =
      '<section class="kpi card"><h3>Ordini</h3><span class="value big">57</span></section>';
    const { doc, fromPanel, posted } = loadPicker(`<main>${card.repeat(4)}</main>`);
    fromPanel({ type: 'mode', on: true });
    const values = Array.from(doc.querySelectorAll('span'));
    for (const value of values) fireEvent.click(value);
    posted().forEach((pick, i) => {
      expect(Array.from(doc.querySelectorAll(String(pick.selector)))).toEqual([values[i]]);
    });
  });

  it('names an element under a duplicated id by its structural path', () => {
    const { doc, fromPanel, posted } = loadPicker(
      '<div id="card"><span>a</span></div><div id="card"><span>b</span></div>',
    );
    fromPanel({ type: 'mode', on: true });
    const second = doc.querySelectorAll('span')[1];
    if (second === undefined) throw new Error('fixture');
    fireEvent.click(second);
    const [pick] = posted();
    expect(Array.from(doc.querySelectorAll(String(pick?.selector)))).toEqual([second]);
  });

  it('fits a deeply nested selector under the panel cap that still finds the element', () => {
    let html = '<span id="leaf">Leaf</span>';
    for (let level = 0; level < 8; level++) {
      html = `<div class="${`level${String(level)}-`.padEnd(40, 'x')} other${String(level)}">${html}</div>`;
    }
    const { doc, fromPanel, posted } = loadPicker(
      html.replace('id="leaf"', 'class="leaf-' + 'y'.repeat(60) + '"'),
    );
    fromPanel({ type: 'mode', on: true });
    const leaf = doc.querySelector('span');
    if (leaf === null) throw new Error('fixture');
    fireEvent.click(leaf);
    const selector = String(posted()[0]?.selector);
    expect(selector.length).toBeLessThanOrEqual(PIN_CAPS.selector);
    expect(doc.querySelector(selector)).toBe(leaf);
  });

  it('keeps a selector under the cap when one level alone is too long', () => {
    const { doc, fromPanel, posted } = loadPicker(`<p class="${'z'.repeat(400)}">a</p><p>b</p>`);
    fromPanel({ type: 'mode', on: true });
    const first = doc.querySelector('p');
    if (first === null) throw new Error('fixture');
    fireEvent.click(first);
    const selector = String(posted()[0]?.selector);
    expect(selector.length).toBeLessThanOrEqual(PIN_CAPS.selector);
    expect(doc.querySelector(selector)).toBe(first);
  });

  it.each([
    [
      'keeps a selector at the panel cap',
      PIN_CAPS.selector - 1,
      `#${'a'.repeat(PIN_CAPS.selector - 1)}`,
    ],
    ['fits a selector one past the panel cap', PIN_CAPS.selector, 'p:nth-of-type(2)'],
  ])('%s', (_, idLength, want) => {
    const { doc, fromPanel, posted } = loadPicker(`<p>a</p><p id="${'a'.repeat(idLength)}">b</p>`);
    fromPanel({ type: 'mode', on: true });
    const second = doc.querySelectorAll('p')[1];
    if (second === undefined) throw new Error('fixture');
    fireEvent.click(second);
    expect(posted()[0]?.selector).toBe(want);
    expect(doc.querySelector(want)).toBe(second);
  });

  it('drops the classes that do not fit and keeps the level that tells the element apart', () => {
    const { doc, fromPanel, posted } = loadPicker(
      `<div><span class="x">first</span></div><div class="${'b'.repeat(200)}"><span class="x">second</span></div>`,
    );
    fromPanel({ type: 'mode', on: true });
    const second = doc.querySelectorAll('span')[1];
    if (second === undefined) throw new Error('fixture');
    fireEvent.click(second);
    expect(posted()[0]).toMatchObject({ selector: 'div:nth-of-type(2)>span', text: 'second' });
  });

  describe('a mark no path under the panel cap tells apart', () => {
    // Two identical branches, each level a second div: the only path that tells the second
    // branch's leaf from the first's climbs every level to the second section.
    let branch = '<span>leaf</span>';
    for (let level = 0; level < 12; level++) branch = `<div></div><div>${branch}</div>`;
    const page = `<section>${branch}</section><section>${branch}</section>`;
    const box = (x: number, y: number) => ({ x, y, width: 30, height: 40 });

    function pickSecondLeaf() {
      const picker = loadPicker(page);
      const win = picker.doc.defaultView as FrameWindow;
      const leaf = picker.doc.querySelectorAll('span')[1];
      if (leaf === undefined) throw new Error('fixture');
      let where = box(10, 20);
      vi.spyOn(win.Element.prototype, 'getBoundingClientRect').mockImplementation(function (
        this: Element,
      ) {
        const { x, y, width, height } = this === leaf ? where : box(0, 0);
        return new win.DOMRect(x, y, width, height);
      });
      picker.fromPanel({ type: 'mode', on: true });
      fireEvent.click(leaf);
      return {
        ...picker,
        win,
        moveLeaf: (x: number, y: number) => {
          where = box(x, y);
        },
      };
    }

    it('sends no selector, and the rect it was picked at', () => {
      const { posted } = pickSecondLeaf();
      const [pick] = posted();
      expect(pick).toMatchObject({ kind: 'element', tag: 'span', text: 'leaf', rect: box(10, 20) });
      expect(pick).not.toHaveProperty('selector');
    });

    it('keeps its marker on the element when the page moves it', () => {
      const { doc, fromPanel, moveLeaf, win } = pickSecondLeaf();
      fromPanel({ type: 'pins', pins: [{ n: 1, rect: box(10, 20) }] });
      moveLeaf(10, 300);
      fireEvent.scroll(win);
      const pin = doc
        .querySelector('aura-annotate')
        ?.shadowRoot?.querySelector<HTMLElement>('[data-annotate-pin="1"]');
      expect(pin?.style.top).toBe('300px');
    });

    it('gives the element to no pin of a later echo', () => {
      const { doc, fromPanel, moveLeaf, win } = pickSecondLeaf();
      fromPanel({ type: 'pins', pins: [] });
      fromPanel({ type: 'pins', pins: [{ n: 1, rect: box(10, 20) }] });
      moveLeaf(10, 300);
      fireEvent.scroll(win);
      const pin = doc
        .querySelector('aura-annotate')
        ?.shadowRoot?.querySelector<HTMLElement>('[data-annotate-pin="1"]');
      expect(pin?.style.top).toBe('20px');
    });
  });

  it("keeps a tap from the artifact's own touch handlers, and lets it scroll", () => {
    const { byId, fromPanel } = loadPicker('<h2 id="kpi">Ordini</h2>');
    const own = vi.fn();
    byId('kpi').addEventListener('touchstart', own);
    byId('kpi').addEventListener('touchend', own);
    fromPanel({ type: 'mode', on: true });
    expect(fireEvent.touchStart(byId('kpi'))).toBe(true);
    expect(fireEvent.touchEnd(byId('kpi'))).toBe(true);
    expect(own).not.toHaveBeenCalled();
    fromPanel({ type: 'mode', on: false });
    fireEvent.touchStart(byId('kpi'));
    expect(own).toHaveBeenCalledOnce();
  });

  it('hides the hover outline when the page scrolls under the mouse', () => {
    const { byId, doc, fromPanel } = loadPicker('<h2 id="kpi">Ordini</h2>');
    fromPanel({ type: 'mode', on: true });
    fireEvent.mouseMove(byId('kpi'));
    // The host's shadow holds the pins' layer, then the hover outline, then the drag marquee.
    const hover = doc.querySelector('aura-annotate')?.shadowRoot?.children[1] as HTMLElement;
    expect(hover.style.display).toBe('block');
    fireEvent.scroll(doc.defaultView as Window);
    expect(hover.style.display).toBe('none');
  });

  it('picks inside a form whose controls are named id, tagName and getAttribute', () => {
    const { doc, fromPanel, posted } = loadPicker(
      '<form class="f"><input name="tagName"><input name="id"><input name="getAttribute">' +
        '<input name="children"><input name="parentElement"></form>',
    );
    fromPanel({ type: 'mode', on: true });
    const form = doc.querySelector('form');
    const field = doc.querySelector('input[name="id"]');
    if (form === null || field === null) throw new Error('fixture');
    expect(() => {
      fireEvent.click(form);
      fireEvent.click(field);
    }).not.toThrow();
    expect(posted()).toEqual([
      expect.objectContaining({ kind: 'element', tag: 'form', selector: 'form.f' }),
      expect.objectContaining({ kind: 'element', tag: 'input' }),
    ]);
    expect(doc.querySelector(String(posted()[1]?.selector))).toBe(field);
  });

  it('posts once per pick when the picker is in the page twice', () => {
    const { byId, fromPanel, posted } = loadPicker('<h2 id="kpi">Ordini</h2>', 2);
    fromPanel({ type: 'mode', on: true });
    fireEvent.click(byId('kpi'));
    expect(posted()).toHaveLength(1);
  });
});
