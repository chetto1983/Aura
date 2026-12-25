// Generates it/index.html and en/index.html from the root index.html.
// The root is the x-default page and picks its language at runtime; search
// engines need one static, self-canonical page per language, so this script
// loads the root in Chromium with the language forced, lets the page's own
// applyLang() translate it, and saves the resulting DOM.
//
// Usage, from the site root:  node _tools/build-localized.cjs
// Needs Playwright with Chromium (require('playwright')).
const fs = require('fs');
const path = require('path');
const http = require('http');
const { chromium } = require('playwright');

const ROOT = path.resolve(__dirname, '..');
const BASE = 'https://chetto1983.github.io/Aura/';
const TYPES = { '.html': 'text/html', '.webp': 'image/webp', '.jpg': 'image/jpeg', '.png': 'image/png',
  '.svg': 'image/svg+xml', '.ico': 'image/x-icon', '.webmanifest': 'application/manifest+json' };

function serve() {
  const server = http.createServer((req, res) => {
    const rel = decodeURIComponent(new URL(req.url, 'http://x').pathname).replace(/^\/+/, '') || 'index.html';
    const file = path.join(ROOT, rel);
    if (!file.startsWith(ROOT) || !fs.existsSync(file) || fs.statSync(file).isDirectory()) {
      res.writeHead(404); res.end(); return;
    }
    res.writeHead(200, { 'content-type': TYPES[path.extname(file)] || 'application/octet-stream' });
    fs.createReadStream(file).pipe(res);
  });
  return new Promise((resolve) => server.listen(0, '127.0.0.1', () => resolve(server)));
}

async function render(browser, port, lang) {
  // Reduced motion keeps the page's own scripts from starting the hero story, so the copy
  // serialises the static markup (approval shown, no video src), not a moment of the animation.
  const page = await browser.newPage({ colorScheme: 'light', locale: lang === 'it' ? 'it-IT' : 'en-US', reducedMotion: 'reduce' });
  await page.goto(`http://127.0.0.1:${port}/index.html#${lang}`, { waitUntil: 'domcontentloaded' });
  const html = await page.evaluate(({ lang, url }) => {
    const doc = document.documentElement;
    if (doc.lang !== lang) throw new Error(`page did not switch to ${lang}`);
    doc.setAttribute('data-lang-fixed', lang);
    doc.removeAttribute('data-theme');
    document.body.removeAttribute('class');
    // The head script injects the hero preload at runtime; the copy injects its own.
    document.querySelectorAll('head > link[rel="preload"][as="image"]').forEach((l) => l.remove());
    document.querySelector('link[rel="canonical"]').href = url;
    document.querySelector('meta[property="og:url"]').content = url;
    const ld = document.getElementById('ld-json');
    const graph = JSON.parse(ld.textContent);
    for (const node of graph['@graph']) {
      if (node['@type'] === 'WebPage') { node['@id'] = url + '#webpage'; node.url = url; }
    }
    ld.textContent = JSON.stringify(graph);
    // Language switch: links to the other copy instead of in-place buttons.
    for (const code of ['it', 'en']) {
      const btn = document.getElementById('lang-' + code);
      const a = document.createElement('a');
      a.id = btn.id;
      a.href = `../${code}/`;
      a.hreflang = code;
      a.lang = code;
      a.textContent = btn.textContent;
      a.setAttribute('aria-label', btn.getAttribute('aria-label'));
      a.setAttribute('data-it-aria', btn.getAttribute('data-it-aria'));
      a.setAttribute('data-en-aria', btn.getAttribute('data-en-aria'));
      if (code === lang) a.setAttribute('aria-current', 'page');
      btn.replaceWith(a);
    }
    return '<!doctype html>\n' + doc.outerHTML + '\n';
  }, { lang, url: `${BASE}${lang}/` });
  await page.close();
  // Relative URLs move one level down.
  return html.replace(/(["'\s,(])(assets\/|site\.webmanifest)/g, '$1../$2');
}

(async () => {
  const server = await serve();
  // Falls back to the installed Chrome when Playwright's own Chromium build is missing.
  const browser = await chromium.launch().catch(() => chromium.launch({ channel: 'chrome' }));
  try {
    for (const lang of ['it', 'en']) {
      const html = await render(browser, server.address().port, lang);
      fs.mkdirSync(path.join(ROOT, lang), { recursive: true });
      fs.writeFileSync(path.join(ROOT, lang, 'index.html'), html);
      console.log(`${lang}/index.html ${html.length} bytes`);
    }
  } finally {
    await browser.close();
    server.close();
  }
})().catch((e) => { console.error(e); process.exit(1); });
