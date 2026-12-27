import { readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { expect, test, type Page, type Route } from '@playwright/test';
import { gotoAuthenticated } from './auth';
import { emulateIOSHomeScreen, sharedFiles } from './iosHomeScreen';

const CONV_ID = '77777777-7777-7777-7777-777777777777';
const image = readFileSync(resolve(process.cwd(), 'e2e/fixtures/media/photo.png'));
const video = readFileSync(resolve(process.cwd(), 'e2e/fixtures/media/clip.mp4'));
const audio = readFileSync(resolve(process.cwd(), 'e2e/fixtures/media/music.wav'));
const pdf = readFileSync(resolve(process.cwd(), 'e2e/fixtures/documents/Appunti.pdf'));

function artifactCall(id: string, filename: string, mimeType: string) {
  return {
    id,
    function: { name: 'emit_artifact', arguments: '{}' },
    display: {
      type: 'local_artifact',
      tool_call_id: id,
      artifact: { asset_id: id, filename, mime_type: mimeType, size_bytes: 4096 },
    },
  };
}

function conversationSnapshot(): string {
  const groups = [
    [
      artifactCall('image-1', 'First.png', 'image/png'),
      artifactCall('image-2', 'Second.png', 'image/png'),
    ],
    [artifactCall('video-1', 'clip.mp4', 'video/mp4')],
    [artifactCall('audio-1', 'recording.wav', 'audio/wav')],
    [artifactCall('image-fail', 'broken.png', 'image/png')],
    [artifactCall('pdf-1', 'Appunti.pdf', 'application/pdf')],
  ];
  const messages: Record<string, unknown>[] = [];
  groups.forEach((calls, index) => {
    messages.push({ id: `user-${String(index)}`, role: 'user', content: 'Show media' });
    messages.push({
      id: `assistant-${String(index)}`,
      role: 'assistant',
      content: '',
      toolCalls: calls,
    });
    for (const call of calls) {
      messages.push({
        id: `result-${call.id}`,
        role: 'tool',
        toolCallId: call.id,
        content: call.id,
      });
    }
  });
  return JSON.stringify({ type: 'MESSAGES_SNAPSHOT', messages });
}

async function installConversationRoutes(page: Page) {
  const record = {
    id: CONV_ID,
    title: 'Media displays',
    status: 'active',
    total_input_tokens: 0,
    total_output_tokens: 0,
    total_cached_tokens: 0,
    total_cost_usd: 0,
  };
  await page.route('**/api/conversations*', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify(
        route.request().url().includes(`/api/conversations/${CONV_ID}`) ? record : [record],
      ),
    }),
  );
  await page.route('**/api/conversations/*/rot-events', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/api/approvals', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: '[]' }),
  );
  await page.route('**/threads/*/messages*', (route) =>
    route.fulfill({ status: 200, contentType: 'application/json', body: conversationSnapshot() }),
  );
}

async function fulfillMediaRange(route: Route, bytes: Buffer, contentType: string) {
  const range = route.request().headers().range;
  const match = /^bytes=(\d+)-(\d*)$/.exec(range ?? '');
  if (match === null) {
    await route.fulfill({
      status: 200,
      contentType,
      body: bytes,
      headers: { 'Accept-Ranges': 'bytes', 'X-Content-Type-Options': 'nosniff' },
    });
    return;
  }
  const start = Number(match[1]);
  const end = match[2] === '' ? bytes.length - 1 : Math.min(Number(match[2]), bytes.length - 1);
  if (start >= bytes.length) {
    await route.fulfill({
      status: 416,
      headers: { 'Content-Range': `bytes */${String(bytes.length)}` },
    });
    return;
  }
  await route.fulfill({
    status: 206,
    contentType,
    body: bytes.subarray(start, end + 1),
    headers: {
      'Accept-Ranges': 'bytes',
      'Content-Range': `bytes ${String(start)}-${String(end)}/${String(bytes.length)}`,
      'X-Content-Type-Options': 'nosniff',
    },
  });
}

test('trusted images group while audio, video and failed previews keep asset controls', async ({
  page,
}) => {
  await installConversationRoutes(page);
  await page.route('**/api/assets/*/download', async (route) => {
    const id = new URL(route.request().url()).pathname.split('/')[3];
    if (id === 'image-fail') {
      await route.fulfill({ status: 404 });
    } else if (id === 'image-1' || id === 'image-2') {
      await route.fulfill({ status: 200, contentType: 'image/png', body: image });
    } else {
      await route.continue();
    }
  });
  await page.route('**/api/assets/audio-1/stream', (route) =>
    fulfillMediaRange(route, audio, 'audio/wav'),
  );
  await page.route('**/api/assets/video-1/stream', (route) =>
    fulfillMediaRange(route, video, 'video/mp4'),
  );
  await gotoAuthenticated(page, `/c/${CONV_ID}`);

  const gallery = page.locator('[data-slot="image-gallery"]');
  await expect(gallery).toBeVisible();
  await gallery.getByRole('button', { name: 'Open Second.png' }).click();
  const lightbox = page.getByRole('dialog', { name: 'Second.png' });
  await expect(lightbox).toBeVisible();
  await expect(lightbox.getByRole('link', { name: 'Download Second.png' })).toHaveAttribute(
    'href',
    '/api/assets/image-2/download',
  );
  await page.keyboard.press('Escape');
  await expect(lightbox).toHaveCount(0);

  const videoElement = page.locator('video[aria-label="clip.mp4"]');
  await expect(videoElement).toHaveAttribute('src', '/api/assets/video-1/stream');
  await expect(videoElement).not.toHaveAttribute('autoplay');
  await expect(videoElement).toHaveClass(/h-auto/);

  const audioElement = page.locator('audio[src$="/api/assets/audio-1/stream"]');
  await expect(audioElement).toHaveCount(1);
  await expect(audioElement).not.toHaveAttribute('autoplay');
  const seek = page.getByRole('slider', { name: 'Seek' });
  await expect(seek).not.toHaveAttribute('max', '0');
  await seek.focus();
  await seek.press('ArrowRight');
  const firstSeek = await seek.inputValue();
  await seek.press('ArrowRight');
  expect(Number(await seek.inputValue())).toBeGreaterThan(Number(firstSeek));
  await expect(page.getByRole('link', { name: 'Download recording.wav' })).toHaveAttribute(
    'href',
    '/api/assets/audio-1/download',
  );
  await expect(page.getByRole('link', { name: 'Download broken.png' })).toHaveAttribute(
    'href',
    '/api/assets/image-fail/download',
  );

  await page.reload();
  await expect(gallery).toBeVisible();
  await expect(videoElement).not.toHaveAttribute('autoplay');
  await expect(audioElement).not.toHaveAttribute('autoplay');
});

// A delivered PDF's only action used to be the download link, and on an iPad's home-screen
// app that link left the cockpit for iOS's file page with no way back (prd.md §3). Apri
// opens the cockpit's own preview: the page stays where it is, the PDF opens in PdfCraft, and
// its bytes are read from the asset route. On a phone the preview offers the download instead.
test('a delivered PDF opens in the cockpit preview without leaving the page', async ({
  page,
  isMobile,
}) => {
  await installConversationRoutes(page);
  let pdfFetches = 0;
  await page.route('**/api/assets/pdf-1/download', async (route) => {
    pdfFetches += 1;
    await route.fulfill({ status: 200, contentType: 'application/octet-stream', body: pdf });
  });
  await gotoAuthenticated(page, `/c/${CONV_ID}`);
  const conversationURL = page.url();

  await expect(page.getByRole('link', { name: 'Download Appunti.pdf' })).toHaveAttribute(
    'href',
    '/api/assets/pdf-1/download',
  );
  await page.getByRole('button', { name: 'Open Appunti.pdf' }).click();
  const preview = page.getByRole('dialog', { name: 'Appunti.pdf' });
  await expect(preview).toBeVisible();
  const craft = preview.locator('iframe[src="/apps/pdfcraft/?host=parent"]');
  if (isMobile) {
    await expect(preview.getByRole('link', { name: 'Download file' })).toBeVisible();
    await expect(craft).toHaveCount(0);
  } else {
    await expect(craft).toHaveCount(1);
    await expect.poll(() => pdfFetches).toBeGreaterThan(0);
  }
  expect(page.url()).toBe(conversationURL);

  await page.keyboard.press('Escape');
  await expect(preview).toHaveCount(0);
  expect(page.url()).toBe(conversationURL);
});

// On iOS's home-screen app the same card's download would navigate to the file page with no
// way back. There the link hands the PDF to the share sheet, and the page never moves. A tap
// whose activation lapsed during the fetch leaves a "Save" for a second one.
test('a delivered PDF saves through the share sheet in the iOS home-screen app', async ({
  page,
}) => {
  await emulateIOSHomeScreen(page);
  await installConversationRoutes(page);
  await page.route('**/api/assets/pdf-1/download', (route) =>
    route.fulfill({ status: 200, contentType: 'application/octet-stream', body: pdf }),
  );
  const downloads: string[] = [];
  page.on('download', (download) => downloads.push(download.suggestedFilename()));
  await gotoAuthenticated(page, `/c/${CONV_ID}`);
  const conversationURL = page.url();

  await page.getByRole('link', { name: 'Download Appunti.pdf' }).click();
  const save = page.getByRole('link', { name: 'Save' });
  await expect
    .poll(async () => (await sharedFiles(page)).length > 0 || (await save.count()) > 0)
    .toBe(true);
  if ((await sharedFiles(page)).length === 0) await save.click();

  await expect
    .poll(() => sharedFiles(page))
    .toEqual([{ name: 'Appunti.pdf', type: 'application/pdf', size: pdf.length }]);
  expect(downloads).toEqual([]);
  expect(page.url()).toBe(conversationURL);
  await expect(page.getByRole('link', { name: 'Download Appunti.pdf' })).toBeVisible();
});

test('public share audio seeks on its token-scoped stream without a login', async ({ page }) => {
  await page.route('**/s/media-token/data', (route) =>
    route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({
        schema_version: 1,
        title: 'Shared audio',
        model: '',
        created_at: '2026-09-28T00:00:00Z',
        snapshot_at: '2026-09-28T00:00:00Z',
        turns: [],
        artifacts: [
          {
            asset_id: 'audio-1',
            filename: 'recording.wav',
            mime_type: 'audio/wav',
            size_bytes: audio.length,
          },
        ],
      }),
    }),
  );
  const streamRequests: string[] = [];
  await page.route('**/s/media-token/asset/audio-1/stream', (route) => {
    streamRequests.push(route.request().headers().range ?? '');
    return fulfillMediaRange(route, audio, 'audio/wav');
  });
  await page.goto('/s/media-token');
  const player = page.locator('[data-slot="audio-player"]');
  await expect(player).toBeVisible();
  await expect(player.locator('audio')).toHaveAttribute(
    'src',
    /\/s\/media-token\/asset\/audio-1\/stream$/,
  );
  await expect(player.locator('audio')).not.toHaveAttribute('autoplay');
  const seek = page.getByRole('slider', { name: 'Seek' });
  await expect(seek).not.toHaveAttribute('max', '0');
  await seek.focus();
  await seek.press('ArrowRight');
  await seek.press('ArrowRight');
  expect(Number(await seek.inputValue())).toBeGreaterThan(0);
  expect(streamRequests.length).toBeGreaterThan(0);
  await expect(page.getByRole('link', { name: 'Download recording.wav' })).toHaveAttribute(
    'href',
    '/s/media-token/asset/audio-1',
  );
});
