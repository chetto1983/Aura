import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { showPdf } from './pdfView';

type Told = (event: Record<string, unknown>) => void;

const pdfjs = vi.hoisted(() => ({
  viewers: [] as Record<string, unknown>[],
  links: [] as Record<string, unknown>[],
  touch: [] as Record<string, unknown>[],
  asked: [] as Record<string, unknown>[],
  open: undefined as undefined | { resolve: (pdf: unknown) => void; reject: (e: unknown) => void },
  destroyed: 0,
  listeners: new Map<string, (event: Record<string, unknown>) => void>(),
  documents: [] as unknown[],
  scales: [] as number[],
}));

vi.mock('pdfjs-dist/legacy/build/pdf.mjs', () => ({
  version: '0.0.0',
  AnnotationMode: { ENABLE: 1 },
  AnnotationEditorType: { DISABLE: -1 },
  VerbosityLevel: { ERRORS: 0 },
  GlobalWorkerOptions: { workerSrc: '' },
  TouchManager: function TouchManager(options: Record<string, unknown>) {
    pdfjs.touch.push(options);
  },
  getDocument: (options: Record<string, unknown>) => {
    pdfjs.asked.push(options);
    return {
      promise: new Promise((resolve, reject) => {
        pdfjs.open = { resolve, reject };
      }),
      destroy: () => {
        pdfjs.destroyed += 1;
        return Promise.resolve();
      },
    };
  },
}));
vi.mock('pdfjs-dist/legacy/web/pdf_viewer.mjs', () => ({
  LinkTarget: { BLANK: 2 },
  EventBus: class {
    on(name: string, listener: Told) {
      pdfjs.listeners.set(name, listener);
    }
  },
  PDFLinkService: class {
    constructor(options: Record<string, unknown>) {
      pdfjs.links.push(options);
    }
    setViewer() {
      return undefined;
    }
    setDocument() {
      return undefined;
    }
  },
  PDFViewer: class {
    #scale = 1;
    readonly pagesPromise = new Promise(() => undefined);
    constructor(options: Record<string, unknown>) {
      pdfjs.viewers.push(options);
    }
    setDocument(pdf: unknown) {
      pdfjs.documents.push(pdf);
    }
    getPageView() {
      return { width: 400 * this.#scale, scale: this.#scale };
    }
    get currentScale() {
      return this.#scale;
    }
    set currentScale(scale: number) {
      this.#scale = scale;
      pdfjs.scales.push(scale);
    }
    updateScale({ scaleFactor }: { scaleFactor: number }) {
      this.currentScale = this.#scale * scaleFactor;
    }
  },
}));

beforeEach(() => {
  const { viewers, links, touch, asked, documents, scales } = pdfjs;
  for (const list of [viewers, links, touch, asked, documents, scales]) list.length = 0;
  pdfjs.destroyed = 0;
  pdfjs.listeners.clear();
});
afterEach(() => {
  document.body.replaceChildren();
});

const settle = () => new Promise((done) => setTimeout(done));
const tell = (name: string, event: Record<string, unknown> = {}) => {
  pdfjs.listeners.get(name)?.(event);
};

/** open shows a PDF in a box as wide as given, and records what it reports. */
function open(width = 800) {
  const container = document.createElement('div');
  Object.defineProperty(container, 'clientWidth', { configurable: true, value: width });
  container.append(document.createElement('div'));
  document.body.append(container);
  const said: string[] = [];
  const pdf = showPdf({
    container,
    url: '/api/filemanager/direct?id=%2Fa.pdf',
    onDrawn: () => said.push('drawn'),
    onFailed: (why) => said.push(why),
  });
  return { container, said, ...pdf };
}
const named = (name: string, more: object = {}) =>
  Object.assign(new Error('from pdf.js'), { name }, more);

it('runs nothing the paper brings, and opens its links outside', () => {
  open();
  expect(pdfjs.viewers[0]).toMatchObject({ annotationMode: 1, annotationEditorMode: -1 });
  expect(pdfjs.viewers[0]).not.toHaveProperty('scriptingManager');
  expect(pdfjs.links[0]).toMatchObject({ externalLinkTarget: 2 });
  expect(pdfjs.links[0]?.externalLinkRel).toContain('noopener');
});

it('asks Aura alone, and only for the parts of the file it shows', () => {
  open();
  const asked = pdfjs.asked[0] ?? {};
  for (const key of ['cMapUrl', 'standardFontDataUrl', 'wasmUrl', 'iccUrl'])
    expect(asked[key]).toMatch(/^\/[^/].*\/$/);
  expect(asked).toMatchObject({
    url: '/api/filemanager/direct?id=%2Fa.pdf',
    disableAutoFetch: true,
    disableStream: true,
  });
});

it('says the paper is there once its first page is drawn', async () => {
  const { said } = open();
  pdfjs.open?.resolve({ numPages: 2 });
  await settle();
  expect(said).toEqual([]);
  tell('pagerendered', { pageNumber: 1, error: null });
  tell('pagerendered', { pageNumber: 2, error: null });
  expect(said).toEqual(['drawn']);
});

it.each([
  ['a password', named('PasswordException'), 'password'],
  ['a file that is gone', named('ResponseException', { missing: true }), 'gone'],
  ['a server error', named('ResponseException', { missing: false }), 'unreached'],
  ['a lost connection', named('UnknownErrorException'), 'unreached'],
  ['a broken or an empty file', named('InvalidPDFException'), 'broken'],
])('says why it shows nothing: %s', async (_, reason, why) => {
  const { said } = open();
  pdfjs.open?.reject(reason);
  await settle();
  expect(said).toEqual([why]);
});

it('says it cannot show a paper whose first page cannot be drawn', async () => {
  const { said } = open();
  pdfjs.open?.resolve({ numPages: 1 });
  await settle();
  tell('pagerendered', { pageNumber: 1, error: new Error('no') });
  expect(said).toEqual(['broken']);
});

it('keeps the paper when a later page cannot be drawn', async () => {
  const { said } = open();
  pdfjs.open?.resolve({ numPages: 2 });
  await settle();
  tell('pagerendered', { pageNumber: 1, error: null });
  tell('pagerendered', { pageNumber: 2, error: new Error('no') });
  expect(said).toEqual(['drawn']);
});

it('fits the page to the width, and no wider than a sheet on a big screen', () => {
  open(600);
  tell('pagesinit');
  expect(pdfjs.scales.at(-1)).toBeCloseTo(600 / 400);
  open(1800);
  tell('pagesinit');
  expect(pdfjs.scales.at(-1)).toBeCloseTo(820 / 400);
});

it('zooms with Ctrl and the wheel, between two ends, and leaves the plain wheel to scroll', () => {
  const { container } = open(400);
  tell('pagesinit');
  const wheel = (init: WheelEventInit) => {
    const event = new WheelEvent('wheel', { cancelable: true, ...init });
    container.dispatchEvent(event);
    return event.defaultPrevented;
  };
  expect(wheel({ deltaY: -100 })).toBe(false);
  expect(pdfjs.scales.at(-1)).toBeCloseTo(1);
  expect(wheel({ deltaY: -100, ctrlKey: true })).toBe(true);
  expect(pdfjs.scales.at(-1)).toBeCloseTo(1.25);
  for (let i = 0; i < 100; i += 1) wheel({ deltaY: 100, ctrlKey: true });
  expect(pdfjs.scales.at(-1)).toBeCloseTo(0.5);
});

it('zooms under two fingers, and takes its width again when asked', () => {
  const { fit } = open(400);
  tell('pagesinit');
  const pinch = pdfjs.touch[0]?.onPinching as (at: number[], from: number, to: number) => void;
  pinch([10, 10], 100, 150);
  expect(pdfjs.scales.at(-1)).toBeCloseTo(1.5);
  fit();
  expect(pdfjs.scales.at(-1)).toBeCloseTo(1);
});

it('leaves no worker, no page and no late word behind once closed', async () => {
  const { said, close } = open();
  close();
  expect(pdfjs.destroyed).toBe(1);
  expect(pdfjs.documents.at(-1)).toBeNull();
  pdfjs.open?.resolve({ numPages: 1 });
  await settle();
  expect(pdfjs.documents.at(-1)).toBeNull();
  expect(said).toEqual([]);
  expect(pdfjs.touch[0]).toMatchObject({ signal: { aborted: true } });
});
