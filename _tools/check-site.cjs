// Checks the built site the way a visitor meets it: the root, it/ and en/ pages,
// on a desktop and a 360 px phone, with normal and reduced motion.
//
// Usage, from the site root:  NODE_PATH=<web>/node_modules node _tools/check-site.cjs
// Needs Playwright with Chromium. Exits 1 on the first page with a failure.
const fs = require('fs');
const path = require('path');
const http = require('http');
const { chromium } = require('playwright');

const ROOT = path.resolve(__dirname, '..');
const TYPES = { '.html': 'text/html', '.webp': 'image/webp', '.jpg': 'image/jpeg', '.png': 'image/png',
  '.svg': 'image/svg+xml', '.ico': 'image/x-icon', '.webmanifest': 'application/manifest+json',
  '.mp4': 'video/mp4', '.woff2': 'font/woff2', '.txt': 'text/plain', '.xml': 'application/xml' };
const STATES = 7;
const LINES = { it: 'Aspetto la tua approvazione', en: 'Waiting for your approval' };
const ROUTE_LANG = { '/it/': 'it', '/en/': 'en' };
const LANG_LINE = { '/it/': LINES.it, '/en/': LINES.en };

function serve() {
  const server = http.createServer((req, res) => {
    let rel = decodeURIComponent(new URL(req.url, 'http://x').pathname).replace(/^\/+/, '');
    if (rel === '' || rel.endsWith('/')) rel += 'index.html';
    const file = path.join(ROOT, rel);
    if (!file.startsWith(ROOT) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) {
      res.writeHead(404); res.end(); return;
    }
    res.writeHead(200, { 'content-type': TYPES[path.extname(file)] || 'application/octet-stream' });
    fs.createReadStream(file).pipe(res);
  });
  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve(server)));
}

async function visit(browser, url, options) {
  const page = await browser.newPage(options);
  const problems = [];
  page.on('console', (m) => { if (m.type() === 'error') problems.push(`console: ${m.text()}`); });
  page.on('response', (r) => { if (r.status() >= 400) problems.push(`${r.status()} ${r.url()}`); });
  page.on('requestfailed', (r) => {
    // A video the page pauses or swaps aborts its own request; that is not a missing asset.
    if (!/ERR_ABORTED/.test(r.failure()?.errorText || '')) problems.push(`failed ${r.url()}`);
  });
  await page.goto(url, { waitUntil: 'load' });
  await page.waitForTimeout(800);
  return { page, problems };
}

async function checkPage(browser, base, route) {
  const fails = [];
  const desk = await visit(browser, base + route, { viewport: { width: 1280, height: 860 } });
  const p = desk.page;
  if (!(await p.locator('h1').first().isVisible())) fails.push('h1 not visible');
  const states = p.locator('#stati [data-aura-state]');
  const n = await states.count();
  if (n !== STATES) fails.push(`#stati [data-aura-state] count ${n} != ${STATES}`);
  for (let i = 0; i < n; i++) {
    const v = states.nth(i);
    for (const attr of ['poster', 'muted', 'playsinline']) {
      if ((await v.getAttribute(attr)) === null) fails.push(`state ${i} has no ${attr}`);
    }
  }
  const lang = ROUTE_LANG[route];
  if (lang && n) {
    const text = await p.locator('#stati').innerText();
    const other = lang === 'it' ? 'en' : 'it';
    if (!text.includes(LINES[lang])) fails.push(`#stati misses "${LINES[lang]}"`);
    if (text.includes(LINES[other])) fails.push(`#stati shows the ${other} line "${LINES[other]}"`);
  }
  // preload="none" means an unseen video is never fetched: ask for every media file directly.
  const media = await p.evaluate(() => [...document.querySelectorAll('video')].flatMap((v) =>
    [v.currentSrc || v.getAttribute('src') || v.dataset.src, v.poster].filter(Boolean).map((u) => new URL(u, location.href).href)));
  for (const url of new Set(media)) {
    const r = await p.request.get(url);
    if (r.status() >= 400) fails.push(`${r.status()} ${url}`);
  }
  if (n) {
    await states.first().scrollIntoViewIfNeeded();
    await p.waitForTimeout(1500);
    const moving = await p.evaluate(() => [...document.querySelectorAll('#stati video')].filter((v) => v.currentTime > 0).length);
    if (!moving) fails.push('normal motion: no #stati video plays once in view');
  }
  await p.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await p.waitForTimeout(800);
  fails.push(...desk.problems);
  await p.close();

  const phone = await visit(browser, base + route, { viewport: { width: 360, height: 780 } });
  const sw = await phone.page.evaluate(() => document.documentElement.scrollWidth);
  if (sw > 360) fails.push(`phone scrollWidth ${sw} > 360`);
  fails.push(...phone.problems.map((x) => `phone ${x}`));
  await phone.page.close();

  const still = await visit(browser, base + route, { viewport: { width: 1280, height: 860 }, reducedMotion: 'reduce' });
  for (const y of [0.25, 0.5, 0.75, 1]) {
    await still.page.evaluate((f) => window.scrollTo(0, document.body.scrollHeight * f), y);
    await still.page.waitForTimeout(400);
  }
  const playing = await still.page.evaluate(() => [...document.querySelectorAll('video')].filter((v) => !v.paused).length);
  if (playing) fails.push(`reduced motion: ${playing} videos playing`);
  const hero = await still.page.evaluate(() => ({
    card: getComputedStyle(document.querySelector('.card-approval')).opacity,
    line: document.querySelector('#hero-stage .presence-text').textContent,
    working: document.getElementById('hero-stage').classList.contains('is-working'),
  }));
  if (hero.card !== '1' || hero.working) fails.push(`reduced motion: approval card hidden (opacity ${hero.card})`);
  if (LANG_LINE[route] && hero.line !== LANG_LINE[route]) fails.push(`reduced motion: hero line "${hero.line}"`);
  await still.page.close();
  return fails;
}

(async () => {
  const server = await serve();
  const base = `http://127.0.0.1:${server.address().port}`;
  // Falls back to the installed Chrome when Playwright's own Chromium build is missing.
  const browser = await chromium.launch().catch(() => chromium.launch({ channel: 'chrome' }));
  let bad = 0;
  try {
    for (const route of ['/', '/it/', '/en/']) {
      const fails = await checkPage(browser, base, route);
      console.log(`${fails.length ? 'FAIL' : 'PASS'} ${route}${fails.length ? '\n  ' + fails.join('\n  ') : ''}`);
      bad += fails.length;
    }
  } finally {
    await browser.close();
    server.close();
  }
  process.exit(bad ? 1 : 0);
})();
