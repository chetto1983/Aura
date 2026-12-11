import { expect, test, type Frame, type Locator, type Page, type Request } from '@playwright/test';
import { gotoAuthenticated } from './auth';

// Gofer's web client runs in the cockpit's Posta mode, on the cockpit's own origin under
// /MailClient/ (plan 2026-12-09, Task 3). Its basepath.js must keep every request it makes under
// that path: a Gofer script, or markup injected into Gofer, that asks for /api/... must reach
// Gofer's /MailClient/api/..., never the cockpit's API. Gofer is not mocked, so this runs against
// a stack that serves it (the lab VM), opted in with AURA_E2E_MAILCLIENT=1.
//
// The crawl touches only [aura-misura] mail: it opens one (which marks it read) and, in the
// second test, opens a reply and a forward to one and discards both. The operator's other mail
// is never opened.
const base = '/MailClient';
const enabled = process.env.AURA_E2E_MAILCLIENT === '1';
const marker = '[aura-misura]';
const seedHint = `seed a mail whose subject contains ${marker} into the account Gofer reads first`;
// The subject of a test message ([aura-misura]) with an inline image, for the reply step.
const inlineSubject = process.env.AURA_E2E_MAILCLIENT_INLINE_SUBJECT ?? '';
const ready = { timeout: 30_000 };

test.skip(!enabled, 'set AURA_E2E_MAILCLIENT=1 against a stack that serves Gofer at /MailClient/');

interface FrameRequest {
  readonly url: URL;
  readonly fromPosta: boolean;
}

// fromFrame reports whether a request came from frame or a frame inside it, such as Gofer's
// message-body frame. A service worker's request has no frame and throws.
function fromFrame(request: Request, frame: Frame): boolean {
  let current: Frame | null;
  try {
    current = request.frame();
  } catch {
    return false;
  }
  while (current !== null) {
    if (current === frame) return true;
    current = current.parentFrame();
  }
  return false;
}

// openCockpit signs in and answers the origin the cockpit was served from: the mobile-safari
// project reaches it over HTTPS, the others over the plain origin.
async function openCockpit(page: Page): Promise<string> {
  await gotoAuthenticated(page, '/');
  return new URL(page.url()).origin;
}

async function openPosta(page: Page): Promise<Frame> {
  // Desktop and mobile expose the same mode button under different nav landmarks.
  await page
    .getByRole('button', { name: /^(Mail|Posta)$/ })
    .first()
    .click();
  const element = page.locator(`iframe[src="${base}/"]`);
  await expect(element).toHaveCount(1);
  const frame = await (await element.elementHandle())?.contentFrame();
  if (!frame) throw new Error('the Posta frame has no content frame');
  await expect.poll(() => frame.url(), ready).toContain(`${base}/`);
  return frame;
}

// walk moves the frame to one of Gofer's routes and waits for an element of that page. Never
// networkidle: Gofer's EventSource keeps the network busy for as long as the page is open.
async function walk(frame: Frame, origin: string, path: string, readySelector: string) {
  await frame.goto(`${origin}${base}${path}`, { waitUntil: 'domcontentloaded' });
  expect(new URL(frame.url()).pathname.startsWith(`${base}/`)).toBe(true);
  await expect(frame.locator(readySelector).first()).toBeAttached(ready);
}

// measuredRows are the rows of the list whose subject holds text, with Gofer's list (cards) and
// table layouts alike.
function measuredRows(frame: Frame, text: string, draft: boolean): Locator {
  return frame.locator(`.mail-list-item[data-email-id][data-is-draft="${String(draft)}"]`).filter({
    has: frame.locator('[data-mail-card-field="subject"], [data-mail-table-cell="subject"]', {
      hasText: text,
    }),
  });
}

function searchPath(query: string): string {
  return `/mail/search?q=${encodeURIComponent(query)}`;
}

// openMeasuredMessage searches for aura-misura, opens the first message (never a draft) whose
// subject holds subject, and waits until its body has loaded: Gofer removes the body's loader
// once the body frame reports its height. It answers the message's id.
async function openMeasuredMessage(frame: Frame, origin: string, subject: string): Promise<string> {
  await frame.goto(`${origin}${base}${searchPath('aura-misura')}`, {
    waitUntil: 'domcontentloaded',
  });
  const row = measuredRows(frame, subject, false).first();
  await expect(row, `no message whose subject holds "${subject}": ${seedHint}`).toBeAttached(ready);
  const id = await row.getAttribute('data-email-id');
  if (id === null || !/^\d+$/.test(id)) throw new Error(`the row has no message id: ${String(id)}`);
  await row.locator(':scope > a').click();
  await expect(
    frame.locator(`#mail-view [data-email-body-frame][data-email-id="${id}"]`),
  ).toBeAttached(ready);
  await expect(frame.locator(`[data-email-body-loading="${id}"]`)).toHaveCount(0, ready);
  return id;
}

// draftSaves follows the frame's draft saves still in flight. A reply opens dirty, with its
// quote over autosave's 30 characters, so Gofer may save it as a draft while it is open.
function draftSaves(page: Page): () => number {
  const inFlight = new Set<Request>();
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      new URL(request.url()).pathname === `${base}/compose/draft`
    ) {
      inFlight.add(request);
    }
  });
  const settle = (request: Request) => inFlight.delete(request);
  page.on('requestfinished', settle);
  page.on('requestfailed', settle);
  return () => inFlight.size;
}

// discardCompose closes the open reply or forward through Gofer's own control. A reply or a
// forward always holds a subject, so Gofer asks what to do with it; Discard deletes the draft
// autosave made, when it made one. A save still in flight would name its draft only after the
// discard, so it lands first; the discard's own request is awaited, so the next navigation
// cannot cancel it.
async function discardCompose(page: Page, frame: Frame, savesInFlight: () => number) {
  await expect.poll(savesInFlight, ready).toBe(0);
  const draftID = await frame.evaluate(
    () =>
      Array.from(
        document.querySelectorAll<HTMLInputElement>(
          '#compose-form input[name="draft_id"], #compose-pane-form input[name="draft_id"]',
        ),
      )
        .map((input) => input.value)
        .find((value) => value !== '') ?? '',
  );
  const discarded =
    draftID === ''
      ? Promise.resolve(null)
      : page.waitForResponse(
          (response) => new URL(response.url()).pathname === `${base}/compose/draft/discard`,
        );
  await frame
    .locator(`[data-on-click^='["discardCompose']`)
    .locator('visible=true')
    .first()
    .click();
  await frame
    .locator('[data-compose-close-action="discard"]')
    .locator('visible=true')
    .first()
    .click();
  expect((await discarded)?.ok() ?? true, `the draft ${draftID} was discarded`).toBe(true);
  await expect(frame.locator('[data-compose-editor]').locator('visible=true')).toHaveCount(
    0,
    ready,
  );
}

test('Posta keeps every request of the mail client under /MailClient/', async ({ page }) => {
  test.setTimeout(180_000);
  const requests: FrameRequest[] = [];
  // Attributed as each request is made: a message-body frame is detached, and its parent
  // forgotten, once Gofer moves to another message.
  const opened: { posta?: Frame } = {};
  page.on('request', (request) => {
    requests.push({
      url: new URL(request.url()),
      fromPosta: opened.posta ? fromFrame(request, opened.posta) : false,
    });
  });

  const origin = await openCockpit(page);
  const posta = await openPosta(page);
  opened.posta = posta;

  // Inbox, an [aura-misura] message, settings and search, each through Gofer's own routes. The
  // inbox is only listed: no message of the operator's is opened.
  await walk(posta, origin, '/', '#mail-list-scroll[data-folder-id]');
  const id = await openMeasuredMessage(posta, origin, marker);
  // The message body frame's own request was collected, so its leg was walked.
  expect(
    requests.some((r) => r.fromPosta && r.url.pathname === `${base}/email/${id}/body`),
    `the message leg asked for ${base}/email/${id}/body`,
  ).toBe(true);
  await walk(posta, origin, '/settings', '[data-settings-page]');
  await walk(posta, origin, searchPath('aura-misura'), '.mail-list-item[data-email-id]');

  // A Gofer script asking for the cockpit's API lands on Gofer's.
  const landed = await posta.evaluate(() =>
    fetch('/api/conversations').then((response) => response.url),
  );
  expect(new URL(landed).pathname).toBe(`${base}/api/conversations`);
  // So does markup injected into Gofer that htmx then follows (Review Focus 6).
  await posta.evaluate(() => {
    const link = document.createElement('a');
    link.setAttribute('hx-get', '/api/conversations');
    link.setAttribute('hx-swap', 'none');
    link.setAttribute('data-aura-misura', '');
    document.body.appendChild(link);
    const htmx = (window as unknown as { htmx: { process: (el: Element) => void } }).htmx;
    htmx.process(link);
    link.click();
  });
  await expect
    .poll(
      () =>
        requests.filter((r) => r.fromPosta && r.url.pathname === `${base}/api/conversations`)
          .length,
    )
    .toBeGreaterThanOrEqual(2);

  const sameOrigin = requests.filter((r) => r.fromPosta && r.url.origin === origin);
  expect(sameOrigin.length).toBeGreaterThan(0);
  const escaped = sameOrigin
    .map((r) => r.url.pathname)
    .filter((path) => path !== base && !path.startsWith(`${base}/`));
  expect(escaped, 'requests from the Posta frame outside /MailClient/').toEqual([]);
  expect(
    sameOrigin.some((r) => r.url.pathname === '/api/conversations'),
    'the cockpit API heard from the Posta frame',
  ).toBe(false);
});

test('a reply and a forward keep the quoted message inline image', async ({ page }) => {
  test.skip(
    inlineSubject === '',
    'set AURA_E2E_MAILCLIENT_INLINE_SUBJECT to an [aura-misura] message with an inline image',
  );
  expect(inlineSubject, `the inline-image message must be an ${marker} one`).toContain(marker);
  test.setTimeout(180_000);
  const savesInFlight = draftSaves(page);
  const origin = await openCockpit(page);
  const posta = await openPosta(page);

  for (const mode of ['reply', 'forward']) {
    await openMeasuredMessage(posta, origin, inlineSubject);
    await posta
      .locator(`#mail-view [data-on-click^='["handleReply"'][data-on-click$=',"${mode}"]']`)
      .locator('visible=true')
      .first()
      .click();
    await expect(posta.locator('[data-compose-editor]').locator('visible=true')).toHaveCount(
      1,
      ready,
    );
    // The compose is discarded even when the image is lost, the failure this test is for.
    try {
      const image = posta.locator('[data-compose-editor] img[data-compose-inline-quoted]').first();
      await expect(image).toBeVisible(ready);
      expect(await image.getAttribute('src')).toMatch(
        /^\/MailClient\/api\/attachments\/\d+\/preview$/,
      );
      expect(await image.evaluate((img: HTMLImageElement) => img.naturalWidth)).toBeGreaterThan(0);
    } finally {
      await discardCompose(page, posta, savesInFlight);
    }
  }

  // No draft of the run is left: the measured message is listed again, and no draft beside it.
  await walk(
    posta,
    origin,
    searchPath('aura-misura'),
    '.mail-list-item[data-email-id][data-is-draft="false"]',
  );
  await expect(measuredRows(posta, marker, false).first()).toBeAttached(ready);
  await expect(measuredRows(posta, 'aura-misura', true)).toHaveCount(0);
});
