import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { CRMRichInput } from './CRMRichInput';
import i18n from '@/i18n/i18n';

vi.mock('@/components/RichTextEditor', () => import('@/test/richTextStub'));

const SIGNED = '/api/crm/media/f-1?expires=1765400000&signature=abc';

function Field({ start, seen }: { readonly start: string; readonly seen: (v: string) => void }) {
  const [value, setValue] = useState(start);
  return (
    <CRMRichInput
      id="body"
      label="Testo"
      locked={false}
      value={value}
      onChange={(next) => {
        seen(next);
        setValue(next);
      }}
      attaching={{ saving: false, onUploading: () => undefined }}
    />
  );
}

function renderField(start: string, seen: (v: string) => void = () => undefined) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Field start={start} seen={seen} />
    </QueryClientProvider>,
  );
}

function pick(file: File) {
  fireEvent.change(screen.getByTestId('crm-attach-input'), { target: { files: [file] } });
}

beforeEach(async () => {
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('CRMRichInput', () => {
  it('sends a picked file to the CRM and links it at the end of the text', async () => {
    const sent: { url: string; file: FormDataEntryValue | null }[] = [];
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string, init: RequestInit) => {
        sent.push({ url: input, file: (init.body as FormData).get('file') });
        return Promise.resolve(
          new Response(
            JSON.stringify({
              file_id: 'f-1',
              name: 'offerta.pdf',
              url: SIGNED,
              mime_type: 'application/pdf',
              size: 8,
            }),
          ),
        );
      }),
    );
    const seen = vi.fn();
    renderField('<p>Offerta inviata.</p>', seen);
    pick(new File(['%PDF-1.4'], 'offerta.pdf', { type: 'application/pdf' }));
    const linked = `<p>Offerta inviata.</p><p><a href="${window.location.origin}${SIGNED.replace('&', '&amp;')}">offerta.pdf</a></p>`;
    await waitFor(() => {
      expect(seen).toHaveBeenCalledWith(linked);
    });
    expect(sent.map((call) => call.url)).toEqual(['/api/crm/files']);
    const file = sent[0]?.file;
    expect(file instanceof File ? file.name : file).toBe('offerta.pdf');
    // The editor opens again on the text with the link.
    expect(screen.getByLabelText<HTMLTextAreaElement>('Testo').value).toBe(linked);
  });

  it("says why the CRM refused a file, in the CRM's own words", async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              error: 'crm_refused',
              message: 'I file di tipo exe non sono accettati.',
            }),
            {
              status: 422,
            },
          ),
        ),
      ),
    );
    const seen = vi.fn();
    renderField('<p>x</p>', seen);
    pick(new File(['MZ'], 'setup.exe'));
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Il CRM ha rifiutato la richiesta: I file di tipo exe non sono accettati.',
    );
    expect(seen).not.toHaveBeenCalled();
  });

  it('does not send a file over the limit', async () => {
    const fetch = vi.fn();
    vi.stubGlobal('fetch', fetch);
    renderField('<p>x</p>');
    const big = new File(['x'], 'grande.pdf');
    Object.defineProperty(big, 'size', { value: (10 << 20) + 1 });
    pick(big);
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Il file supera il limite del CRM, 10 MB.',
    );
    expect(fetch).not.toHaveBeenCalled();
  });
});
