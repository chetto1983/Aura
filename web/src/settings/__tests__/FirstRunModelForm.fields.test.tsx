import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import '../../i18n/i18n';
import { FirstRunModelForm } from '../FirstRunModelForm';

// What the first run asks on each service: the rows, their order, their names and the variable
// each one shows. The settings' pages have their own words; this form keeps these.

function stubFetch() {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : String(input);
      const body = url.endsWith('/api/settings')
        ? { restart_required: false, settings: [] }
        : url.endsWith('/llm-routes')
          ? { routes: [] }
          : url.endsWith('/chatgpt/status')
            ? { connected: false, status: 'disconnected' }
            : { models: [] };
      return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }));
    }),
  );
}

const rows = () =>
  [...document.querySelectorAll('[data-setting]')].map((row) => [
    row.querySelector('label')?.textContent,
    row.getAttribute('data-setting'),
  ]);

const MODEL = ['Primary model', 'AURA_LLM_MODEL'];
const ADDRESS = ['Primary base URL', 'AURA_LLM_BASE_URL'];
const REST = [
  ['OpenRouter: sort providers by', 'AURA_OPENROUTER_PROVIDER_SORT'],
  ['Services key monthly cap (USD)', 'AURA_OPENROUTER_SERVICES_CAP_USD'],
  ['OpenRouter management key', 'AURA_OPENROUTER_MANAGEMENT_KEY'],
  ['Image generation model', 'AURA_IMAGE_MODEL'],
  ['Video generation model', 'AURA_VIDEO_MODEL'],
];

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('the first run’s model form', () => {
  it.each([
    ['Cloud', [MODEL, ADDRESS, ...REST]],
    ['Local', [MODEL, ADDRESS, ...REST]],
    ['Ollama', [MODEL, ADDRESS, ...REST]],
    ['ChatGPT', [MODEL, ...REST]],
    ['Claude', [['Claude API key', 'ANTHROPIC_API_KEY'], MODEL, ...REST]],
  ])('asks the same rows in the same order for %s', async (service, expected) => {
    stubFetch();
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
      <QueryClientProvider client={client}>
        <FirstRunModelForm />
      </QueryClientProvider>,
    );
    fireEvent.click(await screen.findByRole('radio', { name: service }));
    expect(rows()).toEqual(expected);
  });
});
