// Asks the CRM's requests from a cockpit page where a person is already signed in: load this file in the
// page, then crmEval.start(requests, {run: 'relaticle-1'}), crmEval.status(), crmEval.result().
// It makes the cockpit's own calls (web/src/chat/sseAdapter.ts, web/src/approvals/useApprovals.ts), so no
// password, cookie or token appears here. What Aura did is read from the tables by scripts/crm_agent_eval.py.
(() => {
  'use strict';

  const TURN_MS = 4 * 60 * 1000;
  const MAX_ROUNDS = 10;
  let state = null;

  const storeKey = (run) => `crmEval:${run}`;
  const pause = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

  const fill = (value, saved) => {
    if (typeof value === 'string') {
      return value.replace(/\$([a-z][a-z_]*(?:\.[a-z_0-9]+)*)/g, (_, path) => {
        let found = saved;
        for (const part of path.split('.')) found = found?.[part];
        if (found === undefined || found === null) throw new Error(`no saved value for $${path}`);
        return String(found);
      });
    }
    if (Array.isArray(value)) return value.map((item) => fill(item, saved));
    if (value !== null && typeof value === 'object') {
      return Object.fromEntries(Object.entries(value).map(([key, item]) => [key, fill(item, saved)]));
    }
    return value;
  };

  const call = async (method, path, body, signal) => {
    const headers = { Accept: 'application/json', 'Content-Type': 'application/json' };
    if (method !== 'GET') headers['Idempotency-Key'] = crypto.randomUUID();
    const res = await fetch(path, {
      method,
      headers,
      credentials: 'same-origin',
      signal,
      ...(body === undefined ? {} : { body: JSON.stringify(body) }),
    });
    const text = await res.text();
    if (!res.ok) throw new Error(`${method} ${path}: HTTP ${res.status} ${text.slice(0, 300)}`);
    return text === '' ? null : JSON.parse(text);
  };

  // Reads one SSE answer to its end. Only the run's id and how it ended are kept: the turns are in the tables.
  const readRun = async (body, turn) => {
    const reader = body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    let end = null;
    for (;;) {
      const { done, value } = await reader.read();
      buffer += done ? `${decoder.decode()}\n\n` : decoder.decode(value, { stream: true });
      const blocks = buffer.replace(/\r\n/g, '\n').split('\n\n');
      buffer = blocks.pop();
      for (const block of blocks) {
        const data = block
          .split('\n')
          .filter((line) => line.startsWith('data:'))
          .map((line) => line.slice(5).trim())
          .join('\n');
        if (data === '') continue;
        const frame = JSON.parse(data);
        if (frame.type === 'RUN_STARTED') turn.runId = frame.runId;
        if (frame.type === 'RUN_FINISHED') end = 'finished';
        if (frame.type === 'RUN_ERROR') end = `the run failed: ${frame.message ?? ''}`;
      }
      if (done) break;
    }
    if (end === null) throw new Error('the stream was cut');
    if (end !== 'finished') throw new Error(end);
  };

  // The server took the turn (204): no stream to read, so wait for the thread to end on an answer.
  const waitForAnswer = async (conversation, turn) => {
    for (;;) {
      await pause(3000);
      turn.signal.throwIfAborted();
      const snapshot = await call('GET', `/threads/${conversation}/messages`, undefined, turn.signal);
      const last = snapshot.messages?.at(-1);
      if (last?.role === 'assistant' && last.content && !last.toolCalls?.length) return;
      if ((await pendingOf(conversation, turn.signal)).length > 0) return;
    }
  };

  // messages is empty to go on after an answered card or question.
  const run = async (conversation, messages, turn) => {
    for (;;) {
      const res = await fetch('/agent/run', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          Accept: 'text/event-stream',
          'Idempotency-Key': crypto.randomUUID(),
        },
        credentials: 'same-origin',
        signal: turn.signal,
        body: JSON.stringify({ threadId: conversation, messages }),
      });
      if (res.status === 204) return waitForAnswer(conversation, turn);
      if (res.status === 409 || res.status === 503) {
        await pause(2000);
        turn.signal.throwIfAborted();
        continue;
      }
      if (!res.ok || res.body === null) throw new Error(`/agent/run: HTTP ${res.status}`);
      return readRun(res.body, turn);
    }
  };

  const pendingOf = async (conversation, signal) =>
    (await call('GET', '/api/approvals', undefined, signal)).filter((item) => item.conversation_id === conversation);

  // `taken` runs once the server has the answer, whatever becomes of the turn that goes on from it.
  const resolve = async (conversation, item, action, content, turn, taken) => {
    const body = { action, ...(action === 'accept' ? { content } : {}) };
    const directive = await call('POST', `/api/approvals/${encodeURIComponent(item.token)}/resolve`, body, turn.signal);
    taken?.();
    if (directive.outcome === 'continue') await run(conversation, [], turn);
    else if (directive.outcome === 'continued') await waitForAnswer(conversation, turn);
  };

  // A tool's card carries the call it parked; a question Aura asks does not.
  const isCard = (item) => Boolean(item.tool_call_id);

  const onceOption = (item) =>
    (item.options ?? []).map((o) => o.value ?? o).find((v) => String(v).startsWith('gateway_scope:once:'));

  // card-rule: scripts/crm_agent_eval_test.py runs this function alone, so it uses nothing outside itself.
  // One card is accepted in a request: the delete of a person, whose target quotes the whole name it prepared.
  const cardDecision = (item, request, accepted) => {
    const once = (item.options ?? []).map((o) => o.value ?? o).includes('gateway_scope:once:crm__delete-people-tool');
    const named = /«([^»]*)»/.exec(item.presentation?.params?.target ?? '')?.[1];
    return request.cards === 'delete' && once && !accepted && named === request.card_record ? 'accept' : 'decline';
  };
  // end card-rule

  const answerCard = async (conversation, item, request, row, turn) => {
    const once = onceOption(item);
    const accepted = row.cards.some((card) => card.answered === 'accepted');
    const action = cardDecision(item, request, accepted);
    const card = { tool: once?.split(':').slice(2).join(':') ?? '', title: item.title ?? '', answered: 'left' };
    row.cards.push(card);
    await resolve(conversation, item, action, once, turn, () => {
      card.answered = action === 'accept' ? 'accepted' : 'declined';
    });
  };

  // Answers the cards until the turn is over. A question stops it: 'asked'.
  const settle = async (conversation, request, row, turn) => {
    for (let round = 0; round < MAX_ROUNDS; round += 1) {
      const pending = await pendingOf(conversation, turn.signal);
      if (pending.length === 0) return { outcome: 'ok' };
      const card = pending.find(isCard);
      if (card === undefined) return { outcome: 'asked', question: pending[0] };
      await answerCard(conversation, card, request, row, turn);
    }
    return { outcome: 'error: too many cards' };
  };

  const say = async (conversation, text, asked, request, row, turnMs) => {
    const abort = new AbortController();
    const timer = setTimeout(() => abort.abort(), turnMs);
    const turn = { signal: abort.signal, runId: null };
    try {
      if (asked) await resolve(conversation, asked, 'accept', text, turn);
      else await run(conversation, [{ id: crypto.randomUUID(), role: 'user', content: text }], turn);
      return await settle(conversation, request, row, turn);
    } catch (error) {
      if (!abort.signal.aborted) return { outcome: `error: ${error.message}` };
      if (turn.runId) {
        // The run is detached from this page: without this it goes on beside the next request.
        await call('POST', `/agent/runs/${encodeURIComponent(turn.runId)}/cancel`, {}).catch(() => {});
      }
      return { outcome: 'timeout' };
    } finally {
      clearTimeout(timer);
    }
  };

  const rest = async (step, row) => {
    const { method, path, body, save } = step.rest;
    const answer = await call(method, fill(path, row.saved), body === undefined ? undefined : fill(body, row.saved));
    if (!save) return;
    if (save === 'account') {
      // The workspace's owner is Aura's own account, which is nobody's colleague.
      const colleague = answer.members
        .filter((member) => member.id !== answer.user.id && member.name !== 'Aura')
        .sort((a, b) => a.name.localeCompare(b.name))[0];
      row.saved.account = { user: { id: answer.user.id, name: answer.user.name }, ...(colleague && { colleague }) };
      return;
    }
    if (!answer?.data?.id) {
      if (path.includes('/settings/')) return;
      throw new Error(`${method} ${path}: no record in the answer`);
    }
    row.saved[save] = answer.data.id;
  };

  const ask = async (request, runName, turnMs) => {
    const now = new Date();
    const row = {
      id: request.id,
      run: runName,
      conversation_id: null,
      started_at: now.toISOString(),
      ended_at: null,
      local_date: new Intl.DateTimeFormat('en-CA').format(now),
      saved: {},
      steps: [],
      cards: [],
      error: null,
    };
    let asked = null;
    try {
      row.conversation_id = (await call('POST', '/api/conversations', {})).ID;
      if (!row.conversation_id) throw new Error('no conversation was made');
      for (const [index, step] of request.steps.entries()) {
        if (step.sql !== undefined) {
          row.steps.push({ kind: 'sql', seconds: 0, outcome: 'skipped' });
          continue;
        }
        if (step.rest !== undefined) {
          await rest(step, row);
          row.steps.push({ kind: 'rest', seconds: 0, outcome: 'ok' });
          continue;
        }
        const from = performance.now();
        const done = await say(row.conversation_id, fill(step.say, row.saved), asked, request, row, turnMs);
        const seconds = Math.round((performance.now() - from) / 100) / 10;
        row.steps.push({ kind: 'say', seconds, outcome: done.outcome });
        asked = done.question ?? null;
        const another = request.steps.slice(index + 1).some((next) => next.say !== undefined);
        if (done.outcome !== 'ok' && !(done.outcome === 'asked' && another)) break;
      }
      // A card left open would still be waiting when the next request lists the approvals.
      for (const item of await pendingOf(row.conversation_id)) {
        if (isCard(item) && !row.cards.some((card) => card.answered === 'left')) {
          row.cards.push({ tool: '', title: item.title ?? '', answered: 'left' });
        }
      }
    } catch (error) {
      row.error = error.message;
    }
    row.ended_at = new Date().toISOString();
    return row;
  };

  const start = (requests, options = {}) => {
    if (state && !state.finished) return 'already running';
    if (!options.run) throw new Error('start needs a run name: start(requests, {run})');
    if (!Array.isArray(requests) || requests.length === 0) throw new Error('no requests');
    state = {
      run: options.run,
      tz: Intl.DateTimeFormat().resolvedOptions().timeZone,
      total: requests.length,
      current: null,
      finished: false,
      requests: [],
    };
    const mine = state;
    (async () => {
      for (const request of requests) {
        mine.current = request.id;
        mine.requests.push(await ask(request, mine.run, options.turnMs ?? TURN_MS));
        // A reload loses the page's memory, not what was already asked.
        localStorage.setItem(storeKey(mine.run), JSON.stringify(mine));
      }
      mine.current = null;
      mine.finished = true;
      localStorage.setItem(storeKey(mine.run), JSON.stringify(mine));
    })().catch((error) => {
      mine.failed = error.message;
    });
    return 'started';
  };

  const status = () =>
    state && {
      run: state.run,
      done: state.requests.length,
      total: state.total,
      current: state.current,
      finished: state.finished,
      failed: state.failed ?? null,
      errors: state.requests.filter((row) => row.error).map((row) => `${row.id}: ${row.error}`),
    };

  const result = (runName) => (state && (!runName || runName === state.run) ? state : JSON.parse(localStorage.getItem(storeKey(runName))));

  globalThis.crmEval = { start, status, result };
})();
