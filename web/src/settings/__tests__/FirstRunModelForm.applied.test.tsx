import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactElement } from 'react';
import '../../i18n/i18n';
import { FirstRunModelForm } from '../FirstRunModelForm';

// Amendment #188: every field reports how it reaches the running daemon, and the banner
// names the rows waiting for a restart.

function renderPanel(
  panel: ReactElement,
  client = new QueryClient({ defaultOptions: { queries: { retry: false } } }),
) {
  return render(<QueryClientProvider client={client}>{panel}</QueryClientProvider>);
}

interface RawItem {
  readonly key: string;
  readonly kind?: 'string' | 'bool' | 'int';
  readonly value?: string;
  readonly overridden?: boolean;
  readonly applied?: 'live' | 'boot' | 'restart';
}

function item(raw: RawItem) {
  return {
    key: raw.key,
    label: raw.key,
    kind: raw.kind ?? 'string',
    secret: false,
    value: raw.value ?? '',
    has_value: (raw.value ?? '') !== '',
    overridden: raw.overridden ?? false,
    applied: raw.applied ?? 'boot',
  };
}

const LIST = {
  restart_required: true,
  restart_keys: ['AURA_LLM_MODEL'],
  settings: [
    item({ key: 'AURA_IMAGE_MODEL', kind: 'string', value: '', applied: 'live' }),
    item({
      key: 'AURA_LLM_MODEL',
      kind: 'string',
      value: 'persisted/model',
      overridden: true,
      applied: 'restart',
    }),
    item({ key: 'AURA_VIDEO_MODEL', kind: 'string', value: 'vid/one', applied: 'boot' }),
  ],
};

function jsonResponse(body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { 'Content-Type': 'application/json' },
  });
}

function stubFetch() {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(jsonResponse(LIST))),
  );
}

describe('FirstRunModelForm — application state', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('labels each field with how it applies and names the restart-bound rows in the banner', async () => {
    stubFetch();
    renderPanel(<FirstRunModelForm />);
    await screen.findByRole('heading', { name: 'Model routing' });

    const applied = (label: string, state: string) =>
      screen
        .getByLabelText(label)
        .closest('[data-setting]')
        ?.querySelector(`[data-applied="${state}"]`)?.textContent;
    expect(applied('Image generation model', 'live')).toBe('Applies immediately');
    expect(applied('Primary model', 'restart')).toBe('Saved — needs a restart');
    expect(applied('Video generation model', 'boot')).toBe('Applied at start-up');
    expect(screen.getByRole('note').textContent).toContain('Restart Aura to apply: AURA_LLM_MODEL');
  });
});
