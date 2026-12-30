// The library first: the viewer reads it from the global the library sets.
import {
  AnnotationEditorType,
  AnnotationMode,
  getDocument,
  GlobalWorkerOptions,
  TouchManager,
  VerbosityLevel,
  version,
} from 'pdfjs-dist/legacy/build/pdf.mjs';
import {
  EventBus,
  LinkTarget,
  PDFLinkService,
  PDFViewer,
} from 'pdfjs-dist/legacy/web/pdf_viewer.mjs';
import workerUrl from 'pdfjs-dist/legacy/build/pdf.worker.min.mjs?url';
import './pdfView.css';

GlobalWorkerOptions.workerSrc = workerUrl;

/** The fonts, character maps and decoders pdf.js asks for by name (vite.config.ts). */
const RESOURCES = import.meta.env.DEV ? '/node_modules/pdfjs-dist/' : `/assets/pdfjs/${version}/`;

/** A sheet on a big screen is no wider than this. */
const WIDEST = 820;
/** The most one turn of the wheel zooms. */
const STEP = 1.25;
/** How far from the width of the page the zoom goes, both ways. */
const SMALLEST = 0.5;
const LARGEST = 8;
/** The page stretches while the zoom moves, and is drawn sharp this long after it stops. */
const REDRAW_MS = 300;

/** Why a PDF cannot be shown. */
export type PdfFailure = 'password' | 'gone' | 'broken' | 'unreached';

export interface ShowPdf {
  /** An absolutely positioned box that scrolls, with one empty div in it for the pages. */
  readonly container: HTMLDivElement;
  readonly url: string;
  /** The first page is on the screen. */
  readonly onDrawn: () => void;
  readonly onFailed: (why: PdfFailure) => void;
}

/** A PDF on the page. */
export interface OpenPdf {
  /** The pages at the width they are given again, whatever they were zoomed to. */
  readonly fit: () => void;
  readonly close: () => void;
}

const clamp = (value: number, low: number, high: number) => Math.min(Math.max(value, low), high);

function failureOf(reason: unknown): PdfFailure {
  if (!(reason instanceof Error)) return 'broken';
  if (reason.name === 'PasswordException') return 'password';
  if ('missing' in reason && reason.missing === true) return 'gone';
  // A lost connection or a server error: the file may well be sound.
  // pdf.js names a refused or dropped connection the second way.
  return ['ResponseException', 'UnknownErrorException'].includes(reason.name)
    ? 'unreached'
    : 'broken';
}

/** showPdf draws a PDF with pdf.js's own viewer, the pages in sight only. Neither the paper's scripts nor its forms run: the viewer is given no scripting manager. */
export function showPdf({ container, url, onDrawn, onFailed }: ShowPdf): OpenPdf {
  const pages = container.firstElementChild as HTMLDivElement;
  const closing = new AbortController();
  const { signal } = closing;
  let told = false;
  const tell = (what: () => void) => {
    if (told || signal.aborted) return;
    told = true;
    what();
  };
  const fail = (reason: unknown) => {
    tell(() => {
      onFailed(failureOf(reason));
    });
  };

  const eventBus = new EventBus();
  const linkService = new PDFLinkService({
    eventBus,
    externalLinkTarget: LinkTarget.BLANK,
    externalLinkRel: 'noopener noreferrer nofollow',
  });
  const options = {
    container,
    viewer: pages,
    eventBus,
    linkService,
    annotationMode: AnnotationMode.ENABLE,
    // The editor would listen to the page's keys.
    annotationEditorMode: AnnotationEditorType.DISABLE,
    enableSelectionRendering: false,
    removePageBorders: true,
    // Read by the constructor, and missing from its type.
    abortSignal: signal,
  };
  const viewer = new PDFViewer(options);
  linkService.setViewer(viewer);

  /** The scale at which the first page takes the width it is given. */
  const fitting = () => {
    const first = viewer.getPageView(0) as { width: number; scale: number } | undefined;
    const side = parseFloat(getComputedStyle(pages).paddingLeft) || 0;
    const room = Math.min(container.clientWidth - 2 * side, WIDEST);
    return first && room > 0 ? (room / first.width) * first.scale : 0;
  };
  // What the person zoomed to: the viewer rounds its scale, and a trackpad's steps are smaller.
  let zoomed = 0;
  const fit = () => {
    const scale = fitting();
    if (zoomed === 0 && scale > 0) viewer.currentScale = scale;
  };
  const zoom = (factor: number, x: number, y: number) => {
    const scale = fitting();
    if (scale === 0) return;
    const now = viewer.currentScale;
    zoomed = clamp((zoomed || now) * factor, scale * SMALLEST, scale * LARGEST);
    const box = container.getBoundingClientRect();
    viewer.updateScale({
      scaleFactor: zoomed / now,
      drawingDelay: REDRAW_MS,
      // The viewer takes the container's offsets off a point it believes is in the window.
      origin: [x - box.left + container.offsetLeft, y - box.top + container.offsetTop],
    });
  };
  container.addEventListener(
    'wheel',
    (event) => {
      if (!event.ctrlKey && !event.metaKey) return;
      event.preventDefault();
      zoom(clamp(Math.exp(-event.deltaY / 100), 1 / STEP, STEP), event.clientX, event.clientY);
    },
    { passive: false, signal },
  );
  new TouchManager({
    container,
    onPinching: ([x, y]: readonly [number, number], before: number, now: number) => {
      zoom(now / before, x, y);
    },
    signal,
  });
  const size = new ResizeObserver(fit);
  size.observe(container);

  eventBus.on('pagesinit', fit);
  eventBus.on('pagerendered', ({ error }: { readonly error: unknown }) => {
    if (error) fail(error);
    else tell(onDrawn);
  });

  const task = getDocument({
    url,
    cMapUrl: `${RESOURCES}cmaps/`,
    standardFontDataUrl: `${RESOURCES}standard_fonts/`,
    wasmUrl: `${RESOURCES}wasm/`,
    iccUrl: `${RESOURCES}iccs/`,
    // Only the bytes of the pages in sight: 300 pages open like two.
    disableAutoFetch: true,
    disableStream: true,
    verbosity: VerbosityLevel.ERRORS,
  });
  task.promise
    .then((pdf) => {
      if (signal.aborted) return undefined;
      linkService.setDocument(pdf);
      viewer.setDocument(pdf);
      return viewer.pagesPromise as Promise<void>;
    })
    .catch(fail);

  return {
    fit: () => {
      zoomed = 0;
      fit();
    },
    close: () => {
      closing.abort();
      size.disconnect();
      viewer.setDocument(null);
      linkService.setDocument(null);
      void task.destroy();
    },
  };
}
