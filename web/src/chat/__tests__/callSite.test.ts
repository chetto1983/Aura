import { expect, it } from 'vitest';
import { callSite } from '../browser/liveBrowserSession';

it('walks the thread once for all the rows that ask about it', () => {
  let reads = 0;
  const ids = ['one', 'two', 'three'];
  const message = {
    role: 'assistant',
    get content() {
      reads += 1;
      return ids.map((toolCallId) => ({
        type: 'tool-call',
        toolCallId,
        toolName: 'browser__agent_browser_open',
        argsText: JSON.stringify({ url: `https://${toolCallId}.example/` }),
      }));
    },
  };
  const messages = [message];

  expect(callSite(messages, 'one')).toBe('one.example');
  const once = reads;
  expect(ids.map((id) => callSite(messages, id))).toEqual(ids.map((id) => `${id}.example`));
  expect(reads).toBe(once);

  // A thread that changed is a new array, and is walked again.
  callSite([message], 'one');
  expect(reads).toBe(once * 2);
});
