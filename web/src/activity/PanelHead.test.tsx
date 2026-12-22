import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import i18n from '../i18n/i18n';
import type { Approval } from '../approvals/useApprovals';
import { ChatActivityProvider } from '../chat/presence/ChatActivityProvider';
import { serve, snapshot } from '../test/activityServer';
import { PanelHead } from './PanelHead';

const approval = (n: number): Approval => ({
  token: `t-${String(n)}`,
  conversation_id: 'conv-a',
  kind: 'clarification',
  question: 'Quale città?',
  priority: 0,
});

function renderHead(onClose = vi.fn()) {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <ChatActivityProvider>
        <PanelHead onClose={onClose} />
      </ChatActivityProvider>
    </QueryClientProvider>,
  );
  return onClose;
}

beforeEach(async () => {
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue(undefined);
  vi.spyOn(HTMLMediaElement.prototype, 'pause').mockImplementation(() => undefined);
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

describe('PanelHead', () => {
  it('shows Aura in the panel variant', () => {
    serve(snapshot());
    renderHead();
    expect(screen.getByTestId('agent-presence')).toHaveAttribute('data-variant', 'panel');
  });

  it.each([
    [1, '1 decisione ti aspetta'],
    [3, '3 decisioni ti aspettano'],
    [100, '100 decisioni ti aspettano'],
  ])('with %i waiting it reads %s', async (count, words) => {
    serve(snapshot(), { approvals: Array.from({ length: count }, (_, n) => approval(n)) });
    renderHead();
    const line = await screen.findByText(words);
    expect(line).toBeInTheDocument();
    expect(line).toHaveAttribute('aria-live', 'polite');
  });

  it('has an empty count line when nothing waits', async () => {
    const fetchMock = serve(snapshot());
    renderHead();
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalled();
    });
    expect(screen.queryByText(/ti aspett/)).toBeNull();
    expect(document.querySelector('p[aria-live]')).toBeEmptyDOMElement();
  });

  // A screen reader misses a live region that is inserted already filled.
  it('fills the live region that was there before the count', async () => {
    serve(snapshot(), { approvals: [approval(0)] });
    renderHead();
    const region = document.querySelector('p[aria-live]');
    expect(region).toBeEmptyDOMElement();
    expect(await screen.findByText('1 decisione ti aspetta')).toBe(region);
  });

  it('seats the state line in the text column beside the disc, not under it', () => {
    serve(snapshot());
    renderHead();
    const disc = document.querySelector('.aura-presence__disc');
    const line = document.querySelector('.aura-presence__line');
    expect(screen.getByTestId('agent-presence')).toHaveAttribute('data-variant', 'panel');
    expect(disc?.parentElement).toBe(line?.parentElement);
    expect(disc?.parentElement?.parentElement?.className).toContain(
      'grid-cols-[auto_minmax(0,1fr)_auto]',
    );
    expect(screen.getByRole('heading', { name: 'Attività' }).className).toContain('col-start-2');
  });

  it('closes through its button', () => {
    serve(snapshot());
    const onClose = renderHead();
    fireEvent.click(screen.getByRole('button', { name: 'Chiudi il pannello attività' }));
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
