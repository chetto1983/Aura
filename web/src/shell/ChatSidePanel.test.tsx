import { render, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import '../i18n/i18n';
import { SidePanelDrawer } from './ChatSidePanel';
import type { SidePanelTenant } from './useSidePanel';

vi.mock('../chat/artifacts/ArtifactsPanel', () => ({
  ArtifactsPanel: () => <div data-testid="artifacts-panel" />,
}));
vi.mock('../chat/workers/WorkerPane', () => ({
  WorkerPane: () => <div data-testid="worker-pane" />,
}));

class FakeEventSource {
  static opened: FakeEventSource[] = [];
  closed = false;
  constructor(readonly url: string) {
    FakeEventSource.opened.push(this);
  }
  addEventListener(): void {
    return undefined;
  }
  removeEventListener(): void {
    return undefined;
  }
  close() {
    this.closed = true;
  }
}

function drawer(tenant: SidePanelTenant | null, open = true) {
  return <SidePanelDrawer open={open} tenant={tenant} conversationId="conv-1" onClose={vi.fn()} />;
}

const BROWSER: SidePanelTenant = { kind: 'browser', session: 'default', epoch: 1 };

describe('SidePanelDrawer browser tenant', () => {
  beforeEach(() => {
    FakeEventSource.opened = [];
    vi.stubGlobal('EventSource', FakeEventSource);
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('mounts the live view while the browser is shown, one stream', () => {
    render(drawer(BROWSER));
    expect(FakeEventSource.opened.map((s) => s.url)).toEqual([
      '/api/browser/sessions/default/stream',
    ]);
    expect(screen.getByRole('dialog', { name: 'Live browser' })).toBeTruthy();
  });

  it('closes the stream when another tenant replaces the browser, and opens one for the next', async () => {
    const { rerender } = render(drawer(BROWSER));
    const [first] = FakeEventSource.opened;

    rerender(drawer({ kind: 'list' }));
    await screen.findByTestId('artifacts-panel');
    expect(first?.closed).toBe(true);
    expect(FakeEventSource.opened).toHaveLength(1);

    rerender(drawer({ kind: 'browser', session: 'bank', epoch: 2 }));
    await waitFor(() => {
      expect(FakeEventSource.opened).toHaveLength(2);
    });
    expect(FakeEventSource.opened[1]?.url).toBe('/api/browser/sessions/bank/stream');
    expect(FakeEventSource.opened[1]?.closed).toBe(false);
  });

  it('opens one stream per session when the browser moves to another session', () => {
    const { rerender } = render(drawer(BROWSER));
    rerender(drawer({ kind: 'browser', session: 'bank', epoch: 2 }));
    expect(FakeEventSource.opened.map((s) => [s.url, s.closed])).toEqual([
      ['/api/browser/sessions/default/stream', true],
      ['/api/browser/sessions/bank/stream', false],
    ]);
  });

  it('remounts the view on an epoch bump: the old stream closes and exactly one new one opens', () => {
    const { rerender } = render(drawer(BROWSER));
    rerender(drawer({ ...BROWSER, epoch: 2 }));
    expect(FakeEventSource.opened.map((s) => [s.url, s.closed])).toEqual([
      ['/api/browser/sessions/default/stream', true],
      ['/api/browser/sessions/default/stream', false],
    ]);
    rerender(drawer({ ...BROWSER, epoch: 2 }));
    expect(FakeEventSource.opened).toHaveLength(2);
  });

  it('has one header: the view carries the close control', () => {
    render(drawer(BROWSER));
    expect(screen.getAllByRole('heading', { name: 'Live browser' })).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Close the browser panel' })).toBeTruthy();
  });

  it('leaves no stream open once the slot is empty or the drawer closed', () => {
    const { rerender } = render(drawer(BROWSER));
    rerender(drawer(null));
    expect(FakeEventSource.opened.every((s) => s.closed)).toBe(true);
    rerender(drawer(BROWSER));
    rerender(drawer(BROWSER, false));
    expect(FakeEventSource.opened.every((s) => s.closed)).toBe(true);
    expect(FakeEventSource.opened).toHaveLength(2);
  });
});
