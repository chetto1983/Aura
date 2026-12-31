import { expect, test, type Locator, type Page, type TestInfo } from '@playwright/test';
import {
  CONV_ID,
  installCalmPrismFixture,
  openCalmPrism,
  type CalmPrismTheme,
} from './support/calmPrismFixture';
import { mail } from './support/approvalMail';
import { expandToolRow } from './support/toolRow';

// A message corrected in its card and sent (spec 2026-12-22 "edit before sending"). What needs a
// browser: the fields where the text was, a keyboard on a phone, and two pages on one card. The
// server is the approval routes' own answers, and the resumed run the translator's frames.

const BODY = Array.from({ length: 40 }, (_, i) =>
  i % 5 === 4 ? '' : `Riga ${String(i + 1)} dell'offerta, con le condizioni e i tempi di consegna.`,
).join('\n');
/** As the model wrote it: other line breaks, and characters no card shows. */
const raw = (text: string) => `${text.replaceAll('\n', '\r\n')}\r\n🙂\u200b`;
const SUBJECT = 'Offerta quadri';
const TOOL = 'mail__send_message';

interface Resolve {
  readonly action: string;
  readonly content?: string;
  readonly edits?: Readonly<Record<string, string>>;
}

/** The server of one card, for every page that opens on it. */
class MailServer {
  readonly posts: Resolve[] = [];
  reads = 0;
  private waiting;
  private sent: Resolve['edits'];

  constructor(private readonly text = BODY) {
    this.waiting = [mail('m1', SUBJECT, `${text}\n🙂`)];
  }

  async serve(page: Page) {
    await page.route('**/api/approvals', (route) => route.fulfill({ json: this.waiting }));
    await page.route('**/api/approvals/*/message', (route) => {
      this.reads += 1;
      return this.waiting.length === 0
        ? route.fulfill({ status: 404, body: 'approval not found or already resolved' })
        : route.fulfill({
            json: {
              fields: [
                { name: 'subject', value: SUBJECT },
                { name: 'body', value: raw(this.text) },
              ],
            },
          });
    });
    await page.route('**/api/approvals/*/resolve', (route) => {
      const post = route.request().postDataJSON() as Resolve;
      this.posts.push(post);
      if (this.waiting.length === 0) {
        return route.fulfill({ status: 404, body: 'approval not found or already resolved' });
      }
      this.waiting = [];
      this.sent = post.edits;
      return route.fulfill({ json: { outcome: 'continue', remaining: 0 } });
    });
    await page.route('**/threads/*/messages*', (route) => route.fulfill({ json: this.thread() }));
    await page.route('**/agent/run', (route) =>
      route.fulfill({ headers: { 'Content-Type': 'text/event-stream' }, body: this.run() }),
    );
  }

  private get edits() {
    return Object.entries(this.sent ?? {}).map(([name, value]) => ({ name, value }));
  }

  private thread() {
    const answered = this.waiting.length === 0;
    return {
      type: 'MESSAGES_SNAPSHOT',
      messages: [
        { id: 'msg-1', role: 'user', content: 'Scrivi ad Anna.' },
        {
          id: 'msg-2',
          parentId: 'msg-1',
          role: 'assistant',
          toolCalls: [
            {
              id: 'm1',
              type: 'function',
              function: { name: TOOL, arguments: JSON.stringify(this.call()) },
              parked: true,
              ...(answered ? {} : { awaitingInput: true }),
              ...(this.edits.length === 0 ? {} : { edits: this.edits }),
            },
          ],
        },
        ...(answered
          ? [
              { id: 'msg-3', parentId: 'msg-2', role: 'tool', toolCallId: 'm1', content: 'sent' },
              { id: 'msg-4', parentId: 'msg-3', role: 'assistant', content: 'Inviata ad Anna.' },
            ]
          : []),
      ],
    };
  }

  private call(edits: Resolve['edits'] = {}) {
    return { to: 'anna.bianchi@example.test', subject: SUBJECT, body: raw(this.text), ...edits };
  }

  private run() {
    const timestamp = Date.parse('2026-07-16T12:00:00Z');
    const frames = [
      { type: 'RUN_STARTED', threadId: CONV_ID, runId: 'resumed' },
      { type: 'TOOL_CALL_START', toolCallId: 'm1', toolCallName: TOOL },
      { type: 'TOOL_CALL_ARGS', toolCallId: 'm1', delta: JSON.stringify(this.call(this.sent)) },
      ...(this.edits.length === 0
        ? []
        : [
            {
              type: 'CUSTOM',
              name: 'aura.tool_edits',
              value: { tool_call_id: 'm1', edits: this.edits },
            },
          ]),
      { type: 'TOOL_CALL_END', toolCallId: 'm1' },
      { type: 'TOOL_CALL_RESULT', messageId: 'r', toolCallId: 'm1', content: 'sent' },
      { type: 'TEXT_MESSAGE_START', messageId: 'a', role: 'assistant' },
      { type: 'TEXT_MESSAGE_CONTENT', messageId: 'a', delta: 'Inviata ad Anna.' },
      { type: 'TEXT_MESSAGE_END', messageId: 'a' },
      { type: 'RUN_FINISHED', outcome: { type: 'success' } },
    ];
    return frames
      .map((frame) => `event: ${frame.type}\ndata: ${JSON.stringify({ ...frame, timestamp })}\n\n`)
      .join('');
  }
}

async function open(page: Page, server: MailServer, theme: CalmPrismTheme = 'dark') {
  await installCalmPrismFixture(page, theme);
  await page.addInitScript(() => {
    localStorage.setItem('aura.language', 'it');
  });
  await server.serve(page);
  await openCalmPrism(page);
  await expect(button(page, 'Invia')).toBeEnabled({ timeout: 15_000 });
}

// In the card: a message of the person's own has an Edit too.
const button = (page: Page, name: string) =>
  page.getByTestId('thread-approvals').getByRole('button', { name, exact: true });
const subject = (page: Page) => page.getByLabel('Oggetto', { exact: true });
const body = (page: Page) => page.getByLabel('Testo', { exact: true });
const values = (page: Page) => page.getByTestId('approval-args');

async function attach(page: Page, testInfo: TestInfo, name: string) {
  await testInfo.attach(`${name}.png`, {
    body: await page.screenshot(),
    contentType: 'image/png',
  });
}

/** Whole on the screen, and nothing over it. */
async function expectReachable(target: Locator) {
  await expect
    .poll(() =>
      target.evaluate((element) => {
        const box = element.getBoundingClientRect();
        const on = document.elementFromPoint(box.x + box.width / 2, box.y + box.height / 2);
        return (
          box.top >= 0 && box.bottom <= innerHeight && (element === on || element.contains(on))
        );
      }),
    )
    .toBe(true);
}

/** Where the caret's line stands: under the thread's top and over the Save bar, in pixels. The body
 *  holds lines short enough not to wrap. */
function caretRoom(page: Page) {
  return body(page).evaluate((field: HTMLTextAreaElement) => {
    const style = getComputedStyle(field);
    const height = Number.parseFloat(style.lineHeight);
    const above = field.value.slice(0, field.selectionStart).split('\n').length - 1;
    const top =
      field.getBoundingClientRect().top + Number.parseFloat(style.paddingTop) + above * height;
    const thread = field.closest('[data-thread-viewport]')?.getBoundingClientRect();
    const bar = field
      .closest('[data-message-editor]')
      ?.querySelector('button')
      ?.getBoundingClientRect();
    if (thread === undefined || bar === undefined) throw new Error('the editor is not drawn');
    return { under: top - thread.top, over: bar.top - top - height };
  });
}

// Every case runs on both projects: a desktop's width on the one, a phone's on the one that
// emulates its pointer and its scale.
test.beforeEach(async ({ page, isMobile }) => {
  await page.setViewportSize(isMobile ? { width: 390, height: 844 } : { width: 1280, height: 900 });
});

for (const theme of ['dark', 'light'] as const) {
  test(`a mail of 40 lines is corrected and sent, ${theme}`, async ({ page }, testInfo) => {
    const server = new MailServer();
    await open(page, server, theme);
    await button(page, 'Modifica').scrollIntoViewIfNeeded();
    await attach(page, testInfo, 'waiting');

    await button(page, 'Modifica').click();
    await expect(subject(page)).toBeFocused();
    await expect(button(page, 'Invia')).toBeDisabled();
    await attach(page, testInfo, 'fields');
    await subject(page).fill('Offerta aggiornata');
    await expectReachable(button(page, 'Salva'));
    await button(page, 'Salva').click();
    await expect(button(page, 'Modifica')).toBeFocused();
    await expect(values(page)).toContainText('Modificato');
    await expect(values(page)).toContainText('Offerta aggiornata');
    expect(server.posts).toEqual([]);
    await values(page).evaluate((element) => {
      element.scrollIntoView({ block: 'start' });
    });
    await attach(page, testInfo, 'saved');

    await button(page, 'Invia').dblclick();
    await expect(page.getByText('Inviata ad Anna.')).toBeVisible();
    expect(server.posts).toEqual([
      {
        action: 'accept',
        content: `gateway_scope:once:${TOOL}`,
        edits: { subject: 'Offerta aggiornata' },
      },
    ]);
    expect(server.reads).toBe(1);

    // What left stays on its row, in the run that sent it and after a reload.
    for (const when of ['sent', 'reloaded']) {
      if (when === 'reloaded') {
        await openCalmPrism(page);
        await expect(page.getByText('Inviata ad Anna.')).toBeVisible({ timeout: 15_000 });
      }
      const row = page.getByTestId('tool-row');
      await expandToolRow(page);
      await expect(row.getByRole('button').first()).toContainText('Modificato');
      await expect(row.getByTestId('tool-body')).toContainText('Offerta aggiornata');
      await expect(row.getByTestId('tool-body')).not.toContainText(SUBJECT);
      await attach(page, testInfo, when);
    }
    const overflow = await page.evaluate(
      () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
    );
    expect(overflow).toBeLessThanOrEqual(0);
  });
}

test('two clicks where Save is answer nothing', async ({ page }) => {
  const server = new MailServer();
  await open(page, server);
  for (const name of ['Salva', 'Annulla']) {
    await button(page, 'Modifica').click();
    await button(page, name).scrollIntoViewIfNeeded();
    await button(page, name).dblclick();
    await expect(button(page, 'Modifica')).toBeVisible();
    await expect(button(page, 'Invia')).toBeEnabled();
  }
  expect(server.posts).toEqual([]);
});

test('the keyboard alone: Escape cancels, Enter held from Save writes nothing', async ({
  page,
}) => {
  const server = new MailServer();
  await open(page, server);
  await button(page, 'Modifica').focus();
  await page.keyboard.press('Enter');
  await expect(subject(page)).toBeFocused();
  await page.keyboard.press('End');
  await page.keyboard.type(' bis');
  await page.keyboard.press('Escape');
  await expect(button(page, 'Modifica')).toBeFocused();
  await expect(values(page)).not.toContainText('bis');

  await page.keyboard.press('Enter');
  await expect(subject(page)).toBeFocused();
  await page.keyboard.press('End');
  await page.keyboard.type(' ter');
  await page.keyboard.press('Tab');
  await expect(body(page)).toBeFocused();
  await page.keyboard.press('Tab');
  await page.keyboard.press('Tab');
  await expect(button(page, 'Salva')).toBeFocused();
  await page.keyboard.down('Enter');
  await page.keyboard.down('Enter');
  await page.keyboard.down('Enter');
  await page.keyboard.up('Enter');
  await expect(button(page, 'Modifica')).toBeFocused();
  await expect(values(page)).toContainText('Offerta quadri ter');
  expect(server.posts).toEqual([]);
});

test('over a phone’s keyboard, or in a low window, the line written and Save stay in reach', async ({
  page,
  isMobile,
}, testInfo) => {
  const full = page.viewportSize();
  if (full === null) throw new Error('the page has no size');
  const press = (name: string) =>
    isMobile ? button(page, name).tap() : button(page, name).click();
  const short = Array.from({ length: 40 }, (_, i) => `Riga ${String(i + 1)}`).join('\n');
  const server = new MailServer(short);
  // A desktop's window is low before the card is touched. On a phone the keyboard takes its height
  // from the page once a field has the focus (interactive-widget=resizes-content).
  const shrink = (height: number) => page.setViewportSize({ width: full.width, height });
  if (!isMobile) await shrink(640);
  await open(page, server);
  await press('Modifica');
  await expect(subject(page)).toBeFocused();
  if (isMobile) await shrink(500);
  await expectReachable(subject(page));
  await expectReachable(button(page, 'Salva'));
  // Where a field does not grow with its text, the person can.
  await expect(body(page)).toHaveCSS('resize', 'vertical');
  await attach(page, testInfo, 'subject');

  await body(page).focus();
  await page.keyboard.press('Control+Home');
  for (let line = 1; line < 40; line += 1) {
    await page.keyboard.press('ArrowDown');
    if (line % 6 !== 0) continue;
    const { under, over } = await caretRoom(page);
    expect(under, `line ${String(line + 1)}`).toBeGreaterThanOrEqual(0);
    expect(over, `line ${String(line + 1)}`).toBeGreaterThanOrEqual(0);
  }
  await page.keyboard.press('End');
  await page.keyboard.type(' bis');
  await expectReachable(button(page, 'Salva'));
  await attach(page, testInfo, 'body');
  await press('Salva');
  await page.setViewportSize(full);
  await press('Invia');
  await expect(page.getByText('Inviata ad Anna.')).toBeVisible();
  expect(server.posts.map(({ edits }) => edits)).toEqual([{ body: `${short} bis\n🙂\u200b` }]);
});

test('a mail sent from another page while it is corrected here', async ({ page }, testInfo) => {
  const server = new MailServer();
  await open(page, server);
  const other = await page.context().newPage();
  await open(other, server);
  await button(page, 'Modifica').click();
  await subject(page).fill('Mai inviata');
  await button(other, 'Invia').click();
  await expect(other.getByText('Inviata ad Anna.')).toBeVisible();

  const gone = page.getByText(
    'Messaggio da inviare · anna.bianchi@example.test · Non più in attesa',
  );
  await expect(gone).toBeVisible({ timeout: 15_000 });
  await expectReachable(gone);
  await expect(button(page, 'Salva')).toHaveCount(0);
  await expect(page.getByText('Mai inviata')).toHaveCount(0);
  await attach(page, testInfo, 'gone');
  expect(server.posts).toEqual([{ action: 'accept', content: `gateway_scope:once:${TOOL}` }]);
});
