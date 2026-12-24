import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import type { ReactElement } from 'react';
import '../../i18n/i18n';
import { ModelSettingsPanel } from '../ModelSettingsPanel';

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
  restart_keys: ['AURA_STT_CLOUD_MODEL'],
  settings: [
    item({ key: 'AURA_TTS_MODEL', kind: 'string', value: '', applied: 'live' }),
    item({
      key: 'AURA_STT_CLOUD_MODEL',
      kind: 'string',
      value: 'whisper-persisted',
      overridden: true,
      applied: 'restart',
    }),
    item({ key: 'AURA_EMBED_MODEL', kind: 'string', value: 'embeddinggemma', applied: 'boot' }),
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

describe('ModelSettingsPanel — application state', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('labels each field with how it applies and names the restart-bound rows in the banner', async () => {
    stubFetch();
    renderPanel(<ModelSettingsPanel groups={['routing', 'backends']} />);
    await screen.findByRole('heading', { name: 'Sidecar and cloud backends' });

    const liveField = screen.getByLabelText('Text-to-speech model').closest('[data-setting]');
    expect(liveField?.querySelector('[data-applied="live"]')?.textContent).toBe(
      'Applies immediately',
    );
    const sttField = screen.getByLabelText('Speech-to-text cloud model').closest('[data-setting]');
    expect(sttField?.querySelector('[data-applied="restart"]')?.textContent).toBe(
      'Saved — needs a restart',
    );
    const embedField = screen.getByLabelText('Embedding model').closest('[data-setting]');
    expect(embedField?.querySelector('[data-applied="boot"]')?.textContent).toBe(
      'Applied at start-up',
    );
    expect(screen.getByRole('note').textContent).toContain(
      'Restart Aura to apply: AURA_STT_CLOUD_MODEL',
    );
  });
});
