import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { StrictMode } from 'react';
import { beforeEach, expect, it, vi } from 'vitest';
import { PdfPaper } from './PdfPaper';
import type { ShowPdf } from './pdfView';
import i18n from '@/i18n/i18n';

const shown = vi.hoisted(
  () => [] as { url: string; open: boolean; fits: number; options: unknown }[],
);
vi.mock('./pdfView', () => ({
  showPdf: (options: ShowPdf) => {
    const paper = { url: options.url, open: true, fits: 0, options };
    shown.push(paper);
    return {
      fit: () => {
        paper.fits += 1;
      },
      close: () => {
        paper.open = false;
      },
    };
  },
}));

beforeEach(async () => {
  shown.length = 0;
  await act(() => i18n.changeLanguage('it'));
});

const onGone = vi.fn();
const paper = (url = '/a.pdf', full = false) => (
  <PdfPaper
    key={url}
    url={url}
    picture={`${url}.png`}
    fileName="fattura.pdf"
    download="/save"
    full={full}
    onGone={onGone}
  />
);
const picture = () => document.querySelector('img');
/** report tells the open paper what became of it, as pdf.js does. */
const report = async (tell: (options: ShowPdf) => void) => {
  await waitFor(() => {
    expect(shown.some((item) => item.open)).toBe(true);
  });
  act(() => {
    tell(shown.at(-1)?.options as ShowPdf);
  });
};

it('shows the kept picture until the first page is drawn', async () => {
  render(paper());
  expect(picture()?.getAttribute('src')).toBe('/a.pdf.png');
  await report((options) => {
    options.onDrawn();
  });
  expect(picture()).toBeNull();
  // With the focus on it, the arrows move it and do not change document.
  expect(screen.getByRole('region', { name: 'Foglio' }).hasAttribute('data-arrows-scroll')).toBe(
    true,
  );
});

it('says it is opening while there is no picture either', async () => {
  render(paper());
  const image = picture();
  if (!image) throw new Error('Missing the kept picture');
  fireEvent.error(image);
  expect(picture()).toBeNull();
  expect(screen.getByRole('status').textContent).toContain('Caricamento');
  await report((options) => {
    options.onDrawn();
  });
  expect(screen.queryByRole('status')).toBeNull();
});

it.each([
  ['password', 'Questo PDF ha una password: non riesco a mostrarlo.', 1],
  ['broken', 'Non riesco a mostrare questo PDF.', 1],
  ['gone', 'Il file di questo documento non c’è più.', 0],
] as const)('says why it shows nothing: %s', async (why, sentence, links) => {
  render(paper());
  await report((options) => {
    options.onFailed(why);
  });
  expect(screen.getByRole('alert').textContent).toContain(sentence);
  expect(picture()).toBeNull();
  expect(screen.queryAllByRole('link', { name: 'Scarica' })).toHaveLength(links);
});

it('offers to try again when the file did not arrive', async () => {
  render(paper());
  await report((options) => {
    options.onFailed('unreached');
  });
  expect(screen.getByRole('alert').textContent).toContain('Il PDF non è arrivato.');
  const before = shown.length;
  fireEvent.click(screen.getByRole('button', { name: 'Riprova' }));
  await waitFor(() => {
    expect(shown.length).toBe(before + 1);
  });
  expect(screen.queryByRole('alert')).toBeNull();
});

it('takes its width again when the whole screen is left', async () => {
  const { rerender } = render(paper());
  await report((options) => {
    options.onDrawn();
  });
  const before = shown[0]?.fits ?? 0;
  rerender(paper('/a.pdf', true));
  expect(shown[0]?.fits).toBe(before);
  rerender(paper());
  expect(shown[0]?.fits).toBe(before + 1);
});

it('closes a paper when the next one comes and when the page goes', async () => {
  const view = render(<StrictMode>{paper()}</StrictMode>);
  await report(() => undefined);
  view.rerender(<StrictMode>{paper('/b.pdf')}</StrictMode>);
  await waitFor(() => {
    expect(shown.filter((item) => item.open).map((item) => item.url)).toEqual(['/b.pdf']);
  });
  view.unmount();
  expect(shown.filter((item) => item.open)).toEqual([]);
});
