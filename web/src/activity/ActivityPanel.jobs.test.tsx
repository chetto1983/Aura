import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import i18n from '../i18n/i18n';
import { FakeEventSource } from '../test/fakeEventSource';
import { JOB, renderJobs, serveJobs } from '../test/jobServer';
import type { PolicyTool } from '../approvals/useApprovalPolicies';
import { APPROVALS_KEY } from '../approvals/useApprovals';
import type { ActivityRow } from './activityApi';

vi.mock('../admin/useAdmin', () => ({
  useCapabilities: () => ({ isAdmin: false }),
}));

const STATUSES = '/api/conversations/conv-job/swarm/events';
const steps = (child: string) => `${STATUSES}?child=${child}`;

function workerStatus(child: string, status: string, extra: Record<string, unknown> = {}) {
  act(() => {
    FakeEventSource.open(STATUSES)?.push({
      type: 'CUSTOM',
      name: 'aura.swarm.worker',
      value: {
        child_id: child,
        status,
        last_event_at: '2026-12-20T08:31:00Z',
        events: 1,
        duration_sec: 1,
        ...extra,
      },
    });
  });
}

function call(child: string, id: string, tool: string, args: unknown) {
  act(() => {
    const source = FakeEventSource.open(steps(child));
    source?.push({ type: 'TOOL_CALL_START', toolCallId: id, toolCallName: tool });
    source?.push({ type: 'TOOL_CALL_ARGS', toolCallId: id, delta: JSON.stringify(args) });
  });
}

function think(child: string, id: string) {
  act(() => {
    const source = FakeEventSource.open(steps(child));
    source?.push({ type: 'REASONING_START', messageId: id });
    source?.push({ type: 'REASONING_MESSAGE_START', messageId: id });
    source?.push({ type: 'REASONING_MESSAGE_CONTENT', messageId: id, delta: 'mah' });
    source?.push({ type: 'REASONING_MESSAGE_END', messageId: id });
    source?.push({ type: 'REASONING_END', messageId: id });
  });
}

async function openSheet(name = 'Tre mini PC a confronto') {
  fireEvent.click(await screen.findByRole('button', { name }));
  return screen.findByRole('dialog', { name });
}

const DOC_ID = '3f2b8c1a-9d4e-4f6a-8b2c-1a2b3c4d5e6f';

const noIds = (text: string) => {
  expect(text).not.toMatch(/f-0123456789abcdef|feedbeef|cafe|conv-job/);
};

beforeEach(async () => {
  FakeEventSource.instances = [];
  await i18n.changeLanguage('it');
});

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('a background job in the activity panel', () => {
  it.each<[NonNullable<ActivityRow['status']>, string]>([
    ['running', 'In corso'],
    ['waiting', 'Aspetta una tua risposta'],
    ['done', 'Fatto'],
    ['failed', 'Non riuscito'],
    ['stopped', 'Fermato'],
  ])('shows a %s job with its title, state and hour, and no id', async (status, words) => {
    serveJobs([{ ...JOB, status }]);
    renderJobs();
    const row = (await screen.findByRole('button', { name: 'Tre mini PC a confronto' })).closest(
      'li',
    );
    expect(row).toHaveTextContent(words);
    expect(row).toHaveTextContent('09:30');
    noIds(document.body.innerHTML.replace(/data-task-opener="[^"]*"/g, ''));
  });

  it('opens its sheet: state, since when, and the steps in the chat’s words', async () => {
    serveJobs([JOB]);
    renderJobs();
    const sheet = await openSheet();
    expect(sheet).toHaveTextContent('In corso');
    expect(sheet).toHaveTextContent('09:30');
    expect(sheet).toHaveTextContent('Non è ancora partito');

    workerStatus('w1-feedbeef', 'running', { run_id: 'run-cafe' });
    call('w1-feedbeef', 'c1', 'web_search', { query: 'mini PC sotto 400 euro' });
    await waitFor(() => {
      expect(sheet).toHaveTextContent('mini PC sotto 400 euro');
    });
    expect(sheet).not.toHaveTextContent('Non è ancora partito');
    expect(sheet).not.toHaveTextContent('web_search');
    expect(sheet).not.toHaveTextContent('Parte 1');
    noIds(sheet.textContent ?? '');
  });

  it('heads each worker’s steps when there are more', async () => {
    serveJobs([{ ...JOB, children: ['w1-feedbeef', 'w2-feedbeef'] }]);
    renderJobs(true);
    const sheet = await openSheet();
    expect(within(sheet).getByText('Parte 1')).toBeInTheDocument();
    expect(within(sheet).getByText('Parte 2')).toBeInTheDocument();
    expect(within(sheet).getAllByText('Non è ancora partito')).toHaveLength(2);
    noIds(sheet.textContent ?? '');
  });

  it('reads the steps again when a worker goes on after its question', async () => {
    serveJobs([{ ...JOB, status: 'waiting' }]);
    renderJobs();
    await openSheet();
    workerStatus('w1-feedbeef', 'needs_user_input');
    act(() => {
      FakeEventSource.open(steps('w1-feedbeef'))?.push({ type: 'RUN_FINISHED', runId: 'r' });
    });
    expect(FakeEventSource.open(steps('w1-feedbeef'))).toBeUndefined();
    workerStatus('w1-feedbeef', 'running');
    expect(FakeEventSource.open(steps('w1-feedbeef'))).toBeDefined();
  });

  it('keeps the steps when the run ends and the status drops its id, and reads a new run', async () => {
    serveJobs([JOB]);
    renderJobs();
    const sheet = await openSheet();
    workerStatus('w1-feedbeef', 'running', { run_id: 'run-cafe' });
    call('w1-feedbeef', 'c1', 'web_search', { query: 'primo giro' });
    await waitFor(() => {
      expect(sheet).toHaveTextContent('primo giro');
    });
    const first = FakeEventSource.open(steps('w1-feedbeef'));
    workerStatus('w1-feedbeef', 'ok');
    expect(sheet).toHaveTextContent('primo giro');
    expect(FakeEventSource.open(steps('w1-feedbeef'))).toBe(first);
    workerStatus('w1-feedbeef', 'ok', { run_id: 'run-2' });
    expect(FakeEventSource.open(steps('w1-feedbeef'))).not.toBe(first);
  });

  it('follows the row’s state while it is open, and drops the button at the end', async () => {
    const server = serveJobs([JOB]);
    const client = renderJobs();
    const sheet = await openSheet();
    expect(within(sheet).getByRole('button', { name: 'Ferma' })).toBeInTheDocument();
    server.setRows([{ ...JOB, status: 'done' }]);
    await act(() => client.invalidateQueries({ queryKey: ['activity'] }));
    await waitFor(() => {
      expect(sheet).toHaveTextContent('Fatto');
    });
    expect(within(sheet).queryByRole('button', { name: 'Ferma' })).toBeNull();
  });

  it.each<NonNullable<ActivityRow['status']>>(['running', 'waiting'])(
    'stops a %s job whole, with one request for however many workers',
    async (status) => {
      const server = serveJobs([{ ...JOB, status, children: ['w1-feedbeef', 'w2-feedbeef'] }]);
      renderJobs();
      const sheet = await openSheet();
      fireEvent.click(within(sheet).getByRole('button', { name: 'Ferma' }));
      await waitFor(() => {
        expect(server.posts).toEqual(['/api/conversations/conv-job/jobs/f-0123456789abcdef/stop']);
      });
      expect(within(sheet).queryByRole('alert')).toBeNull();
    },
  );

  it('says so when the stop fails, and can be pressed again', async () => {
    const server = serveJobs([JOB]);
    server.refuse(503);
    renderJobs();
    const sheet = await openSheet();
    fireEvent.click(within(sheet).getByRole('button', { name: 'Ferma' }));
    const alert = await within(sheet).findByRole('alert');
    expect(alert).toHaveTextContent('Non è riuscito. Riprova.');
    expect(sheet).toHaveTextContent('In corso');
    expect(within(sheet).getByRole('button', { name: 'Ferma' })).toBeEnabled();
  });

  it('reads the open cards again after a stop: a stopped worker’s question is closed', async () => {
    serveJobs([{ ...JOB, status: 'waiting' }]);
    const client = renderJobs();
    const sheet = await openSheet();
    const read = vi.spyOn(client, 'invalidateQueries');
    fireEvent.click(within(sheet).getByRole('button', { name: 'Ferma' }));
    await waitFor(() => {
      expect(read).toHaveBeenCalledWith({ queryKey: [APPROVALS_KEY] });
    });
  });

  it('keeps the button down after a stop until the row’s state changes', async () => {
    const server = serveJobs([JOB]);
    const client = renderJobs();
    const sheet = await openSheet();
    const stop = within(sheet).getByRole('button', { name: 'Ferma' });
    fireEvent.click(stop);
    await waitFor(() => {
      expect(server.posts).toHaveLength(1);
    });
    await act(() => client.invalidateQueries({ queryKey: ['activity'] }));
    expect(stop).toBeDisabled();
    expect(within(sheet).queryByRole('alert')).toBeNull();
    server.setRows([{ ...JOB, status: 'stopped' }]);
    await act(() => client.invalidateQueries({ queryKey: ['activity'] }));
    await waitFor(() => {
      expect(sheet).toHaveTextContent('Fermato');
    });
    expect(within(sheet).queryByRole('button', { name: 'Ferma' })).toBeNull();
  });

  it('names each step in words, with no id', async () => {
    serveJobs([JOB]);
    renderJobs();
    const sheet = await openSheet();
    workerStatus('w1-feedbeef', 'running');
    call('w1-feedbeef', 'c1', 'document_open', { document_id: DOC_ID });
    call('w1-feedbeef', 'c2', 'read_tool_output', { tool_call_id: 'call_cafe' });
    call('w1-feedbeef', 'c3', 'tool_poll', { task_id: DOC_ID });
    call('w1-feedbeef', 'c4', 'swarm_status', { child_id: 'w1-feedbeef' });
    await waitFor(() => {
      expect(sheet).toHaveTextContent('Stato degli agenti');
    });
    expect(
      within(sheet)
        .getAllByRole('listitem')
        .map((item) => item.textContent),
    ).toEqual([
      'Lettura di un documento',
      'Lettura di un risultato',
      'Controllo di un lavoro',
      'Stato degli agenti',
    ]);
  });

  it('keeps the thinking as the newest line alone, and equal lines as one', async () => {
    const server = serveJobs([JOB]);
    const client = renderJobs();
    const sheet = await openSheet();
    const lines = () =>
      within(sheet)
        .getAllByRole('listitem')
        .map((item) => item.textContent);
    workerStatus('w1-feedbeef', 'running');
    think('w1-feedbeef', 'r1');
    call('w1-feedbeef', 'c1', 'office__run', { action: 'a' });
    think('w1-feedbeef', 'r2');
    call('w1-feedbeef', 'c2', 'office__run', { action: 'b' });
    call('w1-feedbeef', 'c3', 'office__run', { action: 'c' });
    call('w1-feedbeef', 'c4', 'web_search', { query: 'prezzi' });
    think('w1-feedbeef', 'r3');
    await waitFor(() => {
      expect(lines()).toEqual(['office', 'Ricerca sul web: prezzi', 'Ragionamento']);
    });
    server.setRows([{ ...JOB, status: 'done' }]);
    await act(() => client.invalidateQueries({ queryKey: ['activity'] }));
    await waitFor(() => {
      expect(lines()).toEqual(['office', 'Ricerca sul web: prezzi']);
    });
  });

  it('says a server’s calls in a row as one line, under the name the person knows', async () => {
    const server = { it: 'Fogli di calcolo', en: 'Spreadsheets' };
    const tools: PolicyTool[] = [
      { name: 'grid__open', summary: '', title: 'Open workbook', server },
      { name: 'grid__run', summary: '', title: 'Write range', server },
    ];
    serveJobs([JOB], tools);
    renderJobs();
    const sheet = await openSheet();
    workerStatus('w1-feedbeef', 'running');
    call('w1-feedbeef', 'c1', 'grid__open', { path: '/workspace/artifacts/conti.xlsx' });
    think('w1-feedbeef', 'r1');
    for (const cell of ['A1', 'A2', 'A3']) {
      call('w1-feedbeef', cell, 'grid__run', { range: `Confronto!${cell}` });
    }
    call('w1-feedbeef', 'c2', 'web_search', { query: 'prezzi' });
    call('w1-feedbeef', 'c3', 'grid__run', { range: 'Confronto!B1' });
    // A server the list does not hold is told by its part of the tool's name.
    call('w1-feedbeef', 'c4', 'notes__read', { path: '/workspace/a.md' });
    await waitFor(() => {
      expect(
        within(sheet)
          .getAllByRole('listitem')
          .map((item) => item.textContent),
      ).toEqual(['Fogli di calcolo', 'Ricerca sul web: prezzi', 'Fogli di calcolo', 'notes']);
    });
  });

  it('says a browser’s steps as the chat’s work rows do, with no session or address', async () => {
    const server = { it: 'Navigatore', en: 'Browser' };
    const tools: PolicyTool[] = [
      { name: 'browser__agent_browser_open', summary: '', title: 'Open page', server },
    ];
    serveJobs([JOB], tools);
    renderJobs();
    const sheet = await openSheet();
    workerStatus('w1-feedbeef', 'running');
    call('w1-feedbeef', 'c0', 'browser__agent_browser_snapshot', { session: 'lavoro' });
    call('w1-feedbeef', 'c1', 'browser__agent_browser_open', {
      url: 'https://it.wikipedia.org/wiki/Roma',
      session: 'lavoro',
    });
    call('w1-feedbeef', 'c2', 'browser__agent_browser_snapshot', { session: 'lavoro' });
    await waitFor(() => {
      expect(
        within(sheet)
          .getAllByRole('listitem')
          .map((item) => item.textContent),
      ).toEqual([
        'Lettura di una pagina',
        'Apertura di una pagina: it.wikipedia.org',
        'Lettura di una pagina: it.wikipedia.org',
      ]);
    });
  });

  it('names a file in a step, never its path', async () => {
    serveJobs([JOB]);
    renderJobs();
    const sheet = await openSheet();
    workerStatus('w1-feedbeef', 'running');
    call('w1-feedbeef', 'c1', 'send_file', { path: '/workspace/artifacts/confronto.xlsx' });
    call('w1-feedbeef', 'c2', 'fs_read', { path: '/workspace/documents/offerta.pdf' });
    await waitFor(() => {
      expect(sheet).toHaveTextContent('Consegna di un file: confronto.xlsx');
      expect(sheet).toHaveTextContent('offerta.pdf');
    });
    expect(sheet).not.toHaveTextContent('/');
  });
});

/** jsdom lays nothing out: the sheet is 300 high, and its content grows with each step and with
 *  the words in it. */
function measured(sheet: HTMLElement, top: number) {
  const height = () =>
    [...sheet.querySelectorAll('li')].reduce((sum, li) => sum + 40 + li.textContent.length, 1000);
  let at = top;
  sheet.style.overflowY = 'auto';
  Object.defineProperties(sheet, {
    clientHeight: { configurable: true, get: () => 300 },
    scrollHeight: { configurable: true, get: height },
    scrollTop: {
      configurable: true,
      get: () => at,
      set: (next: number) => {
        at = Math.min(next, height() - 300);
      },
    },
  });
}

/** Reports the size of what is observed when its words change, as a browser does. */
class Sizes {
  private readonly watch: MutationObserver;
  constructor(report: () => void) {
    this.watch = new MutationObserver(report);
  }
  observe(element: Element) {
    this.watch.observe(element, { childList: true, subtree: true, characterData: true });
  }
  unobserve() {
    this.watch.disconnect();
  }
  disconnect() {
    this.watch.disconnect();
  }
}

describe('the steps of an open job', () => {
  beforeEach(() => {
    vi.stubGlobal('ResizeObserver', Sizes);
  });

  async function running(children = ['w1-feedbeef']) {
    serveJobs([{ ...JOB, children }]);
    renderJobs();
    const sheet = await openSheet();
    for (const child of children) workerStatus(child, 'running');
    return sheet;
  }

  async function step(sheet: HTMLElement, child: string, id: string, query: string) {
    call(child, id, 'web_search', { query });
    await waitFor(() => {
      expect(sheet).toHaveTextContent(query);
    });
  }

  it('keeps a reader who is at the end there', async () => {
    const sheet = await running();
    measured(sheet, 700);
    await step(sheet, 'w1-feedbeef', 'c1', 'primo');
    expect(sheet.scrollTop).toBe(sheet.scrollHeight - 300);
  });

  it('stays at the end when a step’s words arrive after the step', async () => {
    const sheet = await running();
    measured(sheet, 700);
    const source = () => FakeEventSource.open(steps('w1-feedbeef'));
    act(() => {
      source()?.push({ type: 'TOOL_CALL_START', toolCallId: 'c1', toolCallName: 'web_search' });
    });
    await waitFor(() => {
      expect(within(sheet).getAllByRole('listitem')).toHaveLength(1);
    });
    const query = 'un mini PC silenzioso sotto i 400 euro con due porte di rete';
    act(() => {
      source()?.push({
        type: 'TOOL_CALL_ARGS',
        toolCallId: 'c1',
        delta: JSON.stringify({ query }),
      });
    });
    await waitFor(() => {
      expect(sheet).toHaveTextContent(query);
    });
    expect(sheet.scrollTop).toBe(sheet.scrollHeight - 300);
    await step(sheet, 'w1-feedbeef', 'c2', 'secondo');
    expect(sheet.scrollTop).toBe(sheet.scrollHeight - 300);
  });

  it('leaves a reader who scrolled up when the stream then fails', async () => {
    const sheet = await running();
    measured(sheet, 700);
    await step(sheet, 'w1-feedbeef', 'c1', 'primo');
    sheet.scrollTop = 120;
    act(() => {
      FakeEventSource.open(steps('w1-feedbeef'))?.push({ type: 'error' });
    });
    expect(await within(sheet).findByRole('alert')).toBeInTheDocument();
    expect(sheet.scrollTop).toBe(120);
  });

  it('never moves a sheet read from above', async () => {
    const sheet = await running(['w1-feedbeef', 'w2-feedbeef']);
    measured(sheet, 700);
    await step(sheet, 'w1-feedbeef', 'c0', 'zero');
    sheet.scrollTop = 120;
    fireEvent.scroll(sheet);
    await step(sheet, 'w1-feedbeef', 'c1', 'primo');
    await step(sheet, 'w2-feedbeef', 'c2', 'secondo');
    expect(sheet.scrollTop).toBe(120);
    // Back at the end, it follows again.
    sheet.scrollTop = sheet.scrollHeight;
    fireEvent.scroll(sheet);
    await step(sheet, 'w2-feedbeef', 'c3', 'terzo');
    expect(sheet.scrollTop).toBe(sheet.scrollHeight - 300);
  });
});
