import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '@/i18n/i18n';
import { renderCRM, stubCRM } from '@/test/crmServer';
import { mediaQueryList } from '@/test/mediaQuery';

// The pipeline reads each stage by pages, as its column's end comes into view. jsdom has no
// IntersectionObserver: this one records what each column's end watches, and `reach` scrolls it
// into view.
type Seen = (entries: readonly { isIntersecting: boolean }[]) => void;
const watched = new Map<Element, Seen>();

class FakeObserver {
  constructor(private readonly seen: Seen) {}
  observe(node: Element) {
    watched.set(node, this.seen);
  }
  disconnect() {
    for (const [node, seen] of watched) if (seen === this.seen) watched.delete(node);
  }
}

function reach(stage: string) {
  const end = document.querySelector(`[data-stage-end="${stage}"]`);
  const seen = end === null ? undefined : watched.get(end);
  if (seen === undefined) throw new Error(`no end watched for ${stage}`);
  act(() => {
    seen([{ isIntersecting: true }]);
  });
}

const prospect = { id: 'pro', label: 'Prospezione' };

function deals(count: number) {
  return Array.from({ length: count }, (_, index) => {
    const n = String(index + 1).padStart(2, '0');
    return {
      id: `d-${n}`,
      attributes: {
        name: `Trattativa ${n}`,
        created_at: '2026-12-06T08:00:00.000000Z',
        updated_at: `2026-12-06T08:00:${n}.000000Z`,
        custom_fields: { amount: 1000, stage: prospect },
      },
    };
  });
}

function stageOf(url: string) {
  return new URL(url, 'http://x').searchParams.get('filter');
}

beforeEach(async () => {
  vi.stubGlobal('IntersectionObserver', FakeObserver);
  await act(() => i18n.changeLanguage('it'));
});

afterEach(() => {
  watched.clear();
  vi.unstubAllGlobals();
});

async function openPipeline() {
  renderCRM();
  await screen.findByText('Marco Ferraris');
  fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
}

describe('CRMPipeline', () => {
  it("bands each column's header with its stage's colour, and leaves a stage without one plain", async () => {
    stubCRM();
    await openPipeline();
    await screen.findByText('Linea di saldatura robotizzata');
    await waitFor(() => {
      expect(
        document.querySelector('[data-column-id=":pro"]')?.closest('.wx-column')?.classList,
      ).toContain('aura-option-green');
    });
    expect(
      document.querySelector('[data-column-id=":neg"]')?.closest('.wx-column')?.className,
    ).not.toContain('aura-option-');
  });

  it('reads each stage by its option id, and the deals without one, a page each', async () => {
    const { urls } = stubCRM();
    await openPipeline();
    await screen.findByText('Linea di saldatura robotizzata');
    const reads = urls.filter((url) => url.startsWith('/api/crm/opportunities?'));
    expect(reads.map(stageOf).sort()).toEqual(
      [
        { custom_fields: { stage: { $eq: 'neg' } } },
        { custom_fields: { stage: { $eq: 'pro' } } },
        { custom_fields: { stage: { $is_empty: true } } },
      ]
        .map((filter) => JSON.stringify(filter))
        .sort(),
    );
    expect(reads.some((url) => url.includes('page='))).toBe(false);
  });

  it("loads a stage's next page as its column's end comes into view", async () => {
    const { urls } = stubCRM({ deals: deals(30) });
    await openPipeline();
    await screen.findByText('Trattativa 01');
    expect(screen.queryByText('Trattativa 26')).toBeNull();
    expect(urls.filter((url) => url.includes('page=2'))).toEqual([]);
    reach('pro');
    expect(await screen.findByText('Trattativa 30')).toBeTruthy();
    expect(urls.filter((url) => url.includes('page=2'))).toHaveLength(1);
    expect(stageOf(urls.find((url) => url.includes('page=2')) ?? '')).toBe(
      JSON.stringify({ custom_fields: { stage: { $eq: 'pro' } } }),
    );
    // The second page is the last: the end stops watching, and asks nothing more.
    await waitFor(() => {
      expect(document.querySelector('[data-stage-end="pro"]')).toBeNull();
    });
  });

  it('offers a retry after a page that failed, and reads it again', async () => {
    const { urls } = stubCRM({ deals: deals(30), failStage: 'pro' });
    await openPipeline();
    await screen.findByText('Trattativa 01');
    reach('pro');
    expect((await screen.findByRole('alert')).textContent).toContain(
      'Questa fase non si è caricata.',
    );
    fireEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    expect(await screen.findByText('Trattativa 30')).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(urls.filter((url) => url.includes('page=2'))).toHaveLength(2);
    expect(document.querySelector('[data-stage-end="pro"]')).toBeNull();
  });

  it('keeps the board while one stage is read again, and the failed no-stage column with it', async () => {
    let settle: () => void = () => undefined;
    const held = new Promise<void>((resolve) => {
      settle = resolve;
    });
    const { urls } = stubCRM({ deals: deals(3), failNoStage: held });
    await openPipeline();
    await screen.findByText('Trattativa 01');
    // No deal is without a stage, yet its column stays: it is where the retry is.
    expect((await screen.findByRole('alert')).textContent).toContain(
      'Questa fase non si è caricata.',
    );
    expect(screen.getByText(/Senza fase/)).toBeTruthy();
    const card = screen.getByText('Trattativa 01');
    fireEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    // While it is read again, the column says so at its end, and the rest of the board stays.
    expect(await screen.findByRole('status')).toBeTruthy();
    expect(card.isConnected).toBe(true);
    settle();
    await waitFor(() => {
      expect(screen.queryByText(/Senza fase/)).toBeNull();
    });
    // The same card node: the board was never swapped for the loading message.
    expect(card.isConnected).toBe(true);
    expect(urls.filter((url) => url.includes('is_empty'))).toHaveLength(2);
  });

  it('stacks the stages on a phone, where a swipe scrolls, and opens a deal by a tap', async () => {
    vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
    stubCRM();
    await openPipeline();
    const card = await screen.findByText('Linea di saldatura robotizzata');
    expect(document.querySelector('.wx-layout-stack')).not.toBeNull();
    fireEvent.click(card);
    await waitFor(() => {
      expect(document.querySelector('.aura-crm-panel')).not.toBeNull();
    });
  });

  it('keeps the retry of a stage without deals on a phone, where the stack leaves the stage out', async () => {
    vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
    const { urls } = stubCRM({ deals: deals(3), failNoStage: Promise.resolve() });
    await openPipeline();
    await screen.findByText('Trattativa 01');
    const alert = await screen.findByRole('alert');
    expect(alert.textContent).toContain('Senza fase');
    expect(alert.textContent).toContain('Questa fase non si è caricata.');
    fireEvent.click(screen.getByRole('button', { name: 'Riprova' }));
    await waitFor(() => {
      expect(screen.queryByRole('alert')).toBeNull();
    });
    expect(urls.filter((url) => url.includes('is_empty'))).toHaveLength(2);
  });

  it('says a phone pipeline has no deals, where the stack draws no stage', async () => {
    vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
    stubCRM({ deals: [] });
    await openPipeline();
    expect(await screen.findByText('Ancora nessun record.')).toBeTruthy();
  });

  it("keeps a closed stage closed when another stage's page arrives", async () => {
    vi.stubGlobal('matchMedia', (query: string) => mediaQueryList(query, true));
    const [first] = deals(1);
    if (first === undefined) throw new Error('no deal');
    const closing = {
      id: 'd-neg',
      attributes: {
        ...first.attributes,
        name: 'In revisione',
        custom_fields: { amount: 1, stage: { id: 'neg', label: 'Negoziazione/Revisione' } },
      },
    };
    stubCRM({ deals: [...deals(30), closing] });
    await openPipeline();
    const group = (await screen.findByText('In revisione')).closest('.wx-stack-group');
    const closed = () => document.querySelector('[data-stack-column=":neg"].wx-collapsed');
    const toggle = () => {
      const button = group?.querySelector('.wx-toggle');
      if (!(button instanceof HTMLElement)) throw new Error('no toggle on the stage');
      fireEvent.click(button);
    };
    toggle();
    await waitFor(() => {
      expect(closed()).not.toBeNull();
    });
    reach('pro');
    await screen.findByText('Trattativa 30');
    expect(closed()).not.toBeNull();
    toggle();
    await waitFor(() => {
      expect(closed()).toBeNull();
    });
  });

  it('says the CRM is missing when no stage can be read, instead of an empty board', async () => {
    stubCRM({ listStatus: 503 });
    renderCRM();
    await screen.findByRole('alert');
    fireEvent.click(screen.getByRole('button', { name: 'Trattative' }));
    await waitFor(() => {
      expect(screen.getByRole('alert').textContent).toBe(
        'Il CRM del team non è installato o non è avviato.',
      );
    });
    expect(screen.queryByText(/Prospezione/)).toBeNull();
  });
});
