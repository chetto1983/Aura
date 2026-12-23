import type { ReactElement, ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { describe, expect, it, vi } from 'vitest';
import { act, fireEvent, render as renderBare, screen, within } from '@testing-library/react';
import i18n from '../../i18n/i18n';
import type { DisplayPayload } from '../displays/types';
import { ToolActivityCard } from '../ToolActivityCard';
import { toolStatus } from '../toolStatus';
import { createWorkOpenStore, WorkOpenContext } from '../workOpen';

// ToolActivityCard — compact disclosure row (compact-chat spec §3): AC-6 running
// rows NEVER auto-expand; AC-7 settled raw rows expand to the Request/Result
// panel; AC-8 typed displays render behind the row with a collapsed meta hint;
// AC-11 errors stay collapsed with a visible danger "Error" word. The XSS guard
// and the elapsed-duration suites are ported from the pre-compact card.

// The row reads the tools' titles and what is open, so it needs what the cockpit gives it.
function render(ui: ReactElement) {
  // No gc timer: the timer assertions below count the row's own.
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: Infinity } },
  });
  const store = createWorkOpenStore();
  return renderBare(ui, {
    wrapper: ({ children }: { readonly children: ReactNode }) => (
      <QueryClientProvider client={client}>
        <WorkOpenContext value={store}>{children}</WorkOpenContext>
      </QueryClientProvider>
    ),
  });
}
const mark = (name: 'check' | 'x' | 'minus') => row().querySelector(`svg.lucide-${name}`);

function row(): HTMLElement {
  return screen.getByTestId('tool-row');
}
function body(): HTMLElement {
  return screen.getByTestId('tool-body');
}
function trigger(): HTMLElement {
  const button = row().querySelector('button');
  if (button === null) throw new Error('the row has no button');
  return button;
}

describe('ToolActivityCard — compact row (AC-6/AC-7/AC-11)', () => {
  it.each([{ type: 'complete' }, { type: 'incomplete', reason: 'error' }] as const)(
    'shows a result-less $type native part as interrupted, without inventing a duration',
    (partStatus) => {
      render(
        <ToolActivityCard
          toolName="shell_exec"
          argsText="{}"
          startedAt={1000}
          partStatus={partStatus}
        />,
      );
      expect(
        within(row())
          .getAllByText('No known result')
          .some((node) => !node.classList.contains('sr-only')),
      ).toBe(true);
      expect(row().querySelector('.aura-dot-pulse')).toBeNull();
      expect(screen.queryByTestId('tool-elapsed')).toBeNull();
      fireEvent.click(trigger());
      expect(body().hasAttribute('hidden')).toBe(false);
      expect(within(body()).getByText('No result was recorded for this execution.')).toBeTruthy();
      expect(screen.queryByTestId('tool-copy')).toBeNull();
    },
  );

  it('preserves real empty results and does not interrupt a part waiting for input', () => {
    expect(toolStatus({ result: '', partStatus: { type: 'complete' } })).toBe('done');
    expect(
      toolStatus({ result: 'observed', partStatus: { type: 'incomplete', reason: 'error' } }),
    ).toBe('done');
    expect(toolStatus({ partStatus: { type: 'requires-action', reason: 'interrupt' } })).toBe(
      'running',
    );
    expect(toolStatus({ partStatus: { type: 'running' } })).toBe('running');
  });

  it('shows canceled commands explicitly instead of treating a returned result as completion', () => {
    render(
      <ToolActivityCard
        toolName="shell_exec"
        result="[command cancelled]"
        display={{
          type: 'code',
          tool_call_id: 'cancel',
          code: { body: '[command cancelled]', cancelled: true },
        }}
      />,
    );
    expect(
      within(row())
        .getAllByText('Canceled')
        .some((node) => !node.classList.contains('sr-only')),
    ).toBe(true);
    expect(within(row()).queryByText('Done')).toBeNull();
    expect(mark('check')).toBeNull();
  });
  it('AC-6: a running tool renders a COLLAPSED row with pulsing dot and args summary', () => {
    render(<ToolActivityCard toolName="web_search" argsText='{"query":"meteo domani"}' />);
    expect(body().hidden).toBe(true); // the C2 auto-expand is gone
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
    expect(screen.getByText('meteo domani')).toBeTruthy(); // §3.2 query summary
    const dot = row().querySelector('.aura-dot-pulse');
    expect(dot).not.toBeNull();
    expect(dot?.className).toContain('bg-warning');
    // Status word is sr-only — AT hears it, the row stays quiet visually.
    const status = within(row()).getByText('Running');
    expect(status.className).toContain('sr-only');
  });

  it('AC-6: delayed streamed args never auto-expand the row', () => {
    const { rerender } = render(<ToolActivityCard toolName="delayed" />);
    rerender(<ToolActivityCard toolName="delayed" argsText='{"query":"late"}' />);
    expect(body().hidden).toBe(true);
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
  });

  it('AC-7: a settled raw row stays collapsed; expanding reveals Request+Result in a region', () => {
    render(
      <ToolActivityCard
        toolName="web_search"
        argsText='{"query":"meteo"}'
        result='{"answer":42}'
      />,
    );
    expect(body().hidden).toBe(true);
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('true');
    const region = screen.getByRole('region', { name: 'Web search result' });
    expect(region.hidden).toBe(false);
    expect(trigger().getAttribute('aria-controls')).toBe(region.id);
    expect(within(region).getByText('Request')).toBeTruthy();
    expect(within(region).getByText('Result')).toBeTruthy();
    // The panel scroll container caps the payload height (§3.5/§4).
    expect(region.querySelector('.max-h-80.overflow-y-auto')).not.toBeNull();
  });

  it('AC-7: the raw result meta shows the honest char count when settled', () => {
    render(<ToolActivityCard toolName="web_search" result="0123456789" />);
    expect(screen.getByTestId('tool-meta').textContent).toBe('10 chars');
  });

  it('names a built-in in words and keeps its code name in the opened body', () => {
    render(<ToolActivityCard toolName="web_search" result="raw" />);
    expect(within(trigger()).getByText('Web search')).toBeTruthy();
    expect(within(trigger()).queryByText('web_search')).toBeNull();
    expect(within(body()).getByText('web_search')).toBeTruthy();
  });

  it('AC-11: an error row shows a visible danger Failed word, stays collapsed + collapsible', () => {
    render(<ToolActivityCard toolName="web_search" result="boom" isError />);
    expect(body().hidden).toBe(true);
    expect(mark('x')).not.toBeNull();
    // The word is read once, by the eye and by assistive technology alike.
    expect(within(row()).getByText('Failed').className).toContain('text-danger');
    fireEvent.click(trigger());
    expect(body().hidden).toBe(false);
  });

  it('a refused row says Refused in a neutral tone, never the danger Error', () => {
    render(
      <ToolActivityCard
        toolName="web_search"
        result="error: tool dispatch denied by policy"
        isError
        refused
      />,
    );
    expect(mark('x')).toBeNull();
    expect(mark('minus')).not.toBeNull();
    expect(within(row()).getByText('Refused').className).toContain('text-text-muted');
    expect(within(row()).queryByText('Failed')).toBeNull();
    expect(i18n.t('chat.tool.status.refused', { lng: 'it' })).toBe('Rifiutato');
  });

  it('a held row says Not run in a neutral tone, in Italian Non eseguito, never Done', () => {
    render(
      <ToolActivityCard toolName="board" result="Not run: this call comes after board." held />,
    );
    expect(mark('check')).toBeNull();
    expect(mark('minus')).not.toBeNull();
    expect(within(row()).getByText('Not run').className).toContain('text-text-muted');
    expect(within(row()).queryByText('Done')).toBeNull();
    expect(i18n.t('chat.tool.status.notRun', { lng: 'it' })).toBe('Non eseguito');
  });

  it('an unknown-outcome row says it has no known result, as the line says it, in a neutral tone and never Error', () => {
    render(
      <ToolActivityCard
        toolName="skill_manage"
        result="unknown: skill_manage may have run."
        isError
        outcomeUnknown
      />,
    );
    expect(mark('x')).toBeNull();
    expect(mark('minus')).not.toBeNull();
    expect(within(row()).getByText('No known result').className).toContain('text-text-muted');
    expect(within(row()).queryByText('Failed')).toBeNull();
    expect(i18n.t('chat.tool.status.interrupted', { lng: 'it' })).toBe('Senza esito');
    fireEvent.click(trigger());
    expect(
      screen.getByText('Nothing confirmed how this ended: it may have gone through.'),
    ).toBeTruthy();
    expect(screen.queryByText('No result was recorded for this execution.')).toBeNull();
  });

  it('toolStatus puts a refusal ahead of the error it also is', () => {
    expect(toolStatus({ result: 'x', isError: true, refused: true })).toBe('refused');
    expect(toolStatus({ result: 'x', refused: true })).toBe('refused');
    expect(toolStatus({ result: 'x', isError: true, refused: false })).toBe('error');
  });

  it('renders untrusted tool output as TEXT, never as HTML (XSS guard)', () => {
    const payload = '<img src=x onerror="alert(1)"><b>bold</b>';
    render(<ToolActivityCard toolName="evil_tool" result={payload} />);
    fireEvent.click(trigger());
    const pre = screen.getByText(payload);
    expect(pre.tagName.toLowerCase()).toBe('pre');
    expect(pre.textContent).toBe(payload);
    expect(pre.querySelector('img')).toBeNull();
    expect(pre.querySelector('b')).toBeNull();
  });

  it('collapsing while focus is inside the body returns focus to the row trigger', () => {
    render(<ToolActivityCard toolName="web_search" result="raw" />);
    fireEvent.click(trigger());
    const region = body();
    region.tabIndex = -1;
    region.focus();
    fireEvent.click(trigger());
    expect(trigger().getAttribute('aria-expanded')).toBe('false');
    expect(document.activeElement).toBe(trigger());
  });

  it('toolStatus derives the status from result/isError', () => {
    expect(toolStatus({})).toBe('running');
    expect(toolStatus({ result: 'x' })).toBe('done');
    expect(toolStatus({ result: '' })).toBe('done');
    expect(toolStatus({ result: 'x', isError: true })).toBe('error');
    const code: DisplayPayload = {
      type: 'code',
      tool_call_id: 'cancel',
      code: { body: '', cancelled: true },
    };
    expect(toolStatus({ display: code })).toBe('canceled');
    expect(toolStatus({ display: code, isError: true })).toBe('error');
    expect(toolStatus({ result: 'x', display: { ...code, type: 'web_result' } })).toBe('done');
    expect(
      toolStatus({ result: 'x', display: { ...code, code: { body: '', cancelled: false } } }),
    ).toBe('done');
  });
});

describe('ToolActivityCard — typed display behind the row (AC-8)', () => {
  const webDisplay: DisplayPayload = {
    type: 'web_result',
    tool_call_id: 'call-1',
    web_results: [
      { title: 'Result One', url: 'https://example.com/1' },
      { title: 'Result Two', url: 'https://example.com/2' },
    ],
  };

  it('shows the collapsed meta hint and renders the typed display only when expanded', () => {
    render(
      <ToolActivityCard
        toolName="web_search"
        argsText='{"query":"q"}'
        result="settled"
        display={webDisplay}
      />,
    );
    expect(screen.getByTestId('tool-meta').textContent).toBe('2 results');
    expect(body().hidden).toBe(true);
    fireEvent.click(trigger());
    expect(body().hidden).toBe(false);
    expect(screen.getByText('Result One')).toBeTruthy();
    expect(screen.getByText('Result Two')).toBeTruthy();
  });

  it('pluralizes the meta hint for a single result', () => {
    render(
      <ToolActivityCard
        toolName="web_search"
        result="settled"
        display={{ ...webDisplay, web_results: [{ title: 'Only', url: 'https://e.c' }] }}
      />,
    );
    expect(screen.getByTestId('tool-meta').textContent).toBe('1 result');
  });
});

describe('ToolActivityCard — elapsed time', () => {
  it('renders NOTHING when no timing is present (graceful absence — no 0s placeholder)', () => {
    render(<ToolActivityCard toolName="web_search" result="ok" />);
    expect(screen.queryByTestId('tool-elapsed')).toBeNull();
    expect(screen.queryByText(/0\s*s/)).toBeNull();
  });

  it('shows a frozen final duration as ordinary non-live assistive text', () => {
    render(
      <ToolActivityCard toolName="web_search" result="ok" startedAt={1000} finishedAt={3500} />,
    );
    const elapsed = screen.getByTestId('tool-elapsed');
    expect(elapsed.textContent).toBe('2.5 s');
    expect(elapsed.hasAttribute('aria-hidden')).toBe(false);
    expect(elapsed.className).toContain('tabular-nums');
    expect(elapsed.parentElement?.className).toContain('text-text-faint');
  });

  it('formats a settled decimal duration for the active Italian locale', async () => {
    await act(async () => {
      await i18n.changeLanguage('it');
    });
    try {
      render(
        <ToolActivityCard toolName="ricerca" result="ok" startedAt={1000} finishedAt={3500} />,
      );
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('2,5 s');
    } finally {
      await act(async () => {
        await i18n.changeLanguage('en');
      });
    }
  });

  it('ticks while running (aria-hidden) and freezes once a finishedAt arrives', () => {
    vi.useFakeTimers();
    try {
      const t0 = Date.now();
      const { rerender } = render(
        <ToolActivityCard toolName="slow_tool" argsText="{}" startedAt={t0} />,
      );
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('0 s');
      expect(screen.getByTestId('tool-elapsed').getAttribute('aria-hidden')).toBe('true');
      act(() => {
        vi.advanceTimersByTime(2000);
      });
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('2 s');
      rerender(
        <ToolActivityCard
          toolName="slow_tool"
          result="done"
          startedAt={t0}
          finishedAt={t0 + 3750}
        />,
      );
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('3.75 s');
      expect(screen.getByTestId('tool-elapsed').hasAttribute('aria-hidden')).toBe(false);
      act(() => {
        vi.advanceTimersByTime(5000);
      });
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('3.75 s');
    } finally {
      vi.useRealTimers();
    }
  });

  it('clears the ticking interval on unmount — NO timer leak', () => {
    vi.useFakeTimers();
    const clearSpy = vi.spyOn(globalThis, 'clearInterval');
    try {
      vi.setSystemTime(1000);
      const { unmount } = render(
        <ToolActivityCard toolName="slow_tool" argsText="{}" startedAt={1000} />,
      );
      expect(vi.getTimerCount()).toBeGreaterThan(0);
      unmount();
      expect(clearSpy).toHaveBeenCalled();
      expect(vi.getTimerCount()).toBe(0);
    } finally {
      clearSpy.mockRestore();
      vi.useRealTimers();
    }
  });

  it.each([
    { label: 'result', settledProps: { result: 'done' } },
    { label: 'error', settledProps: { isError: true } },
  ])('freezes the duration when $label settles without finishedAt', async ({ settledProps }) => {
    vi.useFakeTimers();
    try {
      const t0 = 1000;
      vi.setSystemTime(t0);
      const { rerender } = render(
        <ToolActivityCard toolName="logical_settle" argsText="{}" startedAt={t0} />,
      );
      act(() => {
        vi.advanceTimersByTime(2000);
      });
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('2 s');
      vi.setSystemTime(t0 + 2500);
      await act(async () => {
        rerender(
          <ToolActivityCard
            toolName="logical_settle"
            argsText="{}"
            startedAt={t0}
            {...settledProps}
          />,
        );
        await Promise.resolve();
      });
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('2.5 s');
      expect(screen.getByTestId('tool-elapsed').hasAttribute('aria-hidden')).toBe(false);
      expect(vi.getTimerCount()).toBe(0);
      act(() => {
        vi.advanceTimersByTime(5000);
      });
      expect(screen.getByTestId('tool-elapsed').textContent).toBe('2.5 s');
    } finally {
      vi.useRealTimers();
    }
  });
});
