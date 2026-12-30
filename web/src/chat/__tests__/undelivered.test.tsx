import { cleanup, fireEvent, screen } from '@testing-library/react';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import i18n from '../../i18n/i18n';
import { open, reset, server, settle, talk } from './mainChatHarness';

// A record of Aura's whose push failed: a reminder, a result or a followed mail.

beforeEach(reset);

afterEach(async () => {
  cleanup();
  vi.unstubAllGlobals();
  await i18n.changeLanguage('en');
});

const SAID = [
  ['it', 'Telegram', 'Non sono riuscita ad avvisarti su Telegram.', 'Copia'],
  ['en', 'WhatsApp', "I couldn't reach you on WhatsApp.", 'Copy'],
] as const;

it.each(SAID)('says in %s that %s could not be told', async (language, channel, words, copy) => {
  await i18n.changeLanguage(language);
  const writeText = vi.fn(() => Promise.resolve());
  vi.stubGlobal(
    'navigator',
    Object.assign(Object.create(navigator) as object, { clipboard: { writeText } }),
  );
  server.turns = [
    ...talk(2),
    { seq: 3, role: 'assistant', content: 'Chiama **Anna**', record: true, undelivered: channel },
  ];
  open();
  const line = await screen.findByText(words);
  await settle();
  // In the message's own bubble, last, where its actions stand beside it.
  expect(line.closest('.aura-bubble')?.textContent).toMatch(/^Chiama Anna/);
  expect(screen.getAllByText(words)).toHaveLength(1);
  fireEvent.click(screen.getAllByRole('button', { name: copy }).at(-1) ?? document.body);
  await settle();
  expect(writeText).toHaveBeenCalledWith(`Chiama **Anna**\n\n${words}`);
});

it('says nothing under a message that got there', async () => {
  server.turns = [...talk(2), { seq: 3, role: 'assistant', content: 'Anna', record: true }];
  open();
  await screen.findByText('Anna');
  expect(screen.queryByText(/couldn't tell you/)).toBeNull();
});
