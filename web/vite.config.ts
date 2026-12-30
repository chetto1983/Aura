import { createHash } from 'node:crypto';
import { existsSync, readFileSync, readdirSync, realpathSync, statSync } from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig, normalizePath, type Plugin, type ResolvedConfig } from 'vite';
import react, { reactCompilerPreset } from '@vitejs/plugin-react';
import babel from '@rolldown/plugin-babel';
import tailwindcss from '@tailwindcss/vite';

const pwaManifest = {
  name: 'Aura',
  short_name: 'Aura',
  start_url: '/',
  display: 'standalone',
  background_color: '#101214',
  theme_color: '#101214',
  lang: 'en',
  scope: '/',
  icons: [
    { src: 'pwa-192.png', sizes: '192x192', type: 'image/png' },
    { src: 'pwa-512.png', sizes: '512x512', type: 'image/png' },
    { src: 'pwa-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
  ],
} as const;

interface PrecacheEntry {
  url: string;
  revision: string;
}

function revisionOf(source: string | Uint8Array): string {
  return createHash('sha256').update(source).digest('hex').slice(0, 16);
}

function publicAssetEntries(publicDir: string): PrecacheEntry[] {
  if (!existsSync(publicDir)) {
    return [];
  }

  return readdirSync(publicDir)
    .filter((fileName) => statSync(join(publicDir, fileName)).isFile())
    .map((fileName) => {
      const source = readFileSync(join(publicDir, fileName));
      return { url: `/${fileName}`, revision: revisionOf(source) };
    });
}

function auraPwaPlugin(): Plugin {
  let config: ResolvedConfig;

  return {
    name: 'aura-pwa',
    apply: 'build',
    configResolved(resolvedConfig) {
      config = resolvedConfig;
    },
    transformIndexHtml() {
      return [
        {
          tag: 'link',
          attrs: { rel: 'manifest', href: '/manifest.webmanifest' },
          injectTo: 'head',
        },
        {
          tag: 'script',
          attrs: { id: 'aura-pwa:register-sw', src: '/registerSW.js' },
          injectTo: 'head',
        },
      ];
    },
    generateBundle(_, bundle) {
      const manifestSource = JSON.stringify(pwaManifest);
      const registerSource =
        "if('serviceWorker' in navigator){window.addEventListener('load',()=>{navigator.serviceWorker.register('/sw.js',{scope:'/'}).catch(()=>undefined)})}\n";

      this.emitFile({ type: 'asset', fileName: 'manifest.webmanifest', source: manifestSource });
      this.emitFile({ type: 'asset', fileName: 'registerSW.js', source: registerSource });

      const bundleEntries = Object.values(bundle)
        .filter((item) => !item.fileName.endsWith('.map'))
        // Hundreds of fonts and maps that few papers ask for: the network has them.
        .filter((item) => !item.fileName.startsWith(PDFJS_PREFIX))
        .map((item) => {
          const source = item.type === 'chunk' ? item.code : item.source;
          return { url: `/${item.fileName}`, revision: revisionOf(String(source)) };
        });

      const generatedEntries = [
        { url: '/index.html', revision: 'app-shell' },
        { url: '/manifest.webmanifest', revision: revisionOf(manifestSource) },
        { url: '/registerSW.js', revision: revisionOf(registerSource) },
      ];

      const entries = [
        ...bundleEntries,
        ...generatedEntries,
        ...publicAssetEntries(config.publicDir),
      ].sort((left, right) => left.url.localeCompare(right.url));
      const cacheName = `aura-precache-${revisionOf(JSON.stringify(entries))}`;
      const swSource = `const CACHE_NAME=${JSON.stringify(cacheName)};
const PRECACHE=${JSON.stringify(entries)};
const PRECACHE_PATHS=new Set(PRECACHE.map((entry)=>entry.url));
self.addEventListener('install',(event)=>{
  event.waitUntil(caches.open(CACHE_NAME).then((cache)=>Promise.all(PRECACHE.map((entry)=>cache.add(entry.url).catch(()=>undefined)))).then(()=>self.skipWaiting()));
});
self.addEventListener('activate',(event)=>{
  event.waitUntil(caches.keys().then((keys)=>Promise.all(keys.filter((key)=>key.startsWith('aura-precache-')&&key!==CACHE_NAME).map((key)=>caches.delete(key)))).then(()=>self.clients.claim()));
});
self.addEventListener('fetch',(event)=>{
  const request=event.request;
  if(request.method!=='GET') return;
  const url=new URL(request.url);
  if(url.origin!==self.location.origin) return;
  if(request.mode==='navigate'){
    event.respondWith(fetch(request).catch(()=>caches.match('/index.html')));
    return;
  }
  // Leaving respondWith untouched keeps API/SSE lifetime independent of this worker.
  // https://developer.mozilla.org/en-US/docs/Web/API/ServiceWorkerGlobalScope/fetch_event
  if(!PRECACHE_PATHS.has(url.pathname)) return;
  event.respondWith(caches.match(request).then((cached)=>cached||fetch(request)));
});
${readFileSync(new URL('./pwa/push-worker.js', import.meta.url), 'utf8')}`;

      this.emitFile({ type: 'asset', fileName: 'sw.js', source: swSource });
    },
  };
}

// pdf.js asks for its fonts, character maps, colour profile and decoders by name, from a folder it
// is told: they cannot carry a hash in their names, so the folder carries the library's version.
// The dev server serves the same files from node_modules (src/documents/pdfView.ts).

const PDFJS = new URL('./node_modules/pdfjs-dist/', import.meta.url);

/** The build's folder for them, up to the version. */
const PDFJS_PREFIX = 'assets/pdfjs/';

/** Everything but QuickJS, which runs a PDF's scripts: the cockpit runs none. */
const PDFJS_FOLDERS: Readonly<Record<string, RegExp>> = {
  cmaps: /./,
  iccs: /./,
  standard_fonts: /./,
  wasm: /^(jbig2|openjpeg|qcms_bg)\.wasm$|^LICENSE_(?!.*QUICKJS)/,
};

function pdfjsAssetsPlugin(): Plugin {
  return {
    name: 'aura-pdfjs-assets',
    apply: 'build',
    generateBundle() {
      const { version } = JSON.parse(readFileSync(new URL('package.json', PDFJS), 'utf8')) as {
        version: string;
      };
      const emit = (name: string) => {
        this.emitFile({
          type: 'asset',
          fileName: `${PDFJS_PREFIX}${version}/${name}`,
          source: readFileSync(new URL(name, PDFJS)),
        });
      };
      emit('LICENSE');
      for (const [folder, wanted] of Object.entries(PDFJS_FOLDERS)) {
        for (const name of readdirSync(new URL(`${folder}/`, PDFJS))) {
          if (wanted.test(name)) emit(`${folder}/${name}`);
        }
      }
    },
  };
}

function auraCssCompatLintPlugin(): Plugin {
  const legacyTextSizeAdjust = /-webkit-text-size-adjust:\s*100%;?/g;

  return {
    name: 'aura-css-compat-lint',
    apply: 'build',
    enforce: 'post',
    generateBundle(_, bundle) {
      for (const item of Object.values(bundle)) {
        if (
          item.type !== 'asset' ||
          !item.fileName.endsWith('.css') ||
          typeof item.source !== 'string'
        ) {
          continue;
        }

        // Tailwind preflight emits this legacy normalization, which webhint flags
        // as a hard compat error in Edge Tools. The app does not rely on it.
        //
        // Strip it IN PLACE and KEEP the original hashed filename. An earlier version
        // renamed the asset to a fresh post-strip hash and rewrote every reference, but
        // under rolldown that rewrite missed the CSS reference inside lazy ROUTE CHUNKS
        // (e.g. AppShell): the chunk kept pointing at the pre-strip hash while the file
        // on disk carried the post-strip hash, so the stylesheet 404'd. Chromium
        // tolerated the failed preload; WebKit/Safari (iOS) strict-MIME-rejected the
        // text/plain 404 and crashed the SPA to its error boundary. Keeping the
        // rolldown-emitted name leaves every reference resolvable; the vite content hash
        // already rotates whenever the source CSS changes, so cache-busting is intact.
        item.source = item.source.replace(legacyTextSizeAdjust, '');
      }
    },
  };
}

// Vite realpaths its root (resolveConfig: safeRealpathSync, fs.realpathSync.native), which
// on Windows restores the drive letter's true case, while import.meta.url keeps the cwd's.
// An alias left on d:/ beside a root on D:/ gives every module behind `@/` a second id, and
// rolldown then bundles a second React (ed3a99014 crashed on useMemoCache). Realpathing
// the alias the same way keeps one id per file whatever case the shell's cwd has.
const srcDir = normalizePath(realpathSync.native(fileURLToPath(new URL('./src', import.meta.url))));

// Plugin order is load-bearing: the React Compiler babel pass MUST precede
// react(), else only Oxc's JSX transform runs and the Compiler silently no-ops
// (RESEARCH Correction #2 / Pitfall 1). @rolldown/plugin-babel exports the plugin
// as default and takes { presets } (RESEARCH's named `babel`/`babelConfig` shape
// predates the shipped 0.2.3 API).
export default defineConfig({
  resolve: {
    alias: { '@': srcDir },
  },
  plugins: [
    babel({ include: /\.[jt]sx?$/, presets: [reactCompilerPreset()] }),
    react(),
    tailwindcss(),
    auraCssCompatLintPlugin(),
    pdfjsAssetsPlugin(),
    auraPwaPlugin(),
  ],
  build: {
    // Go //go:embed is package-relative, so the committed dist co-locates with
    // internal/webui/embed.go (23-01 Deviation #1). This overwrites the placeholder.
    outDir: '../internal/webui/dist',
    emptyOutDir: true,
    sourcemap: false,
    rolldownOptions: {
      checks: {
        // The React Compiler intentionally runs through @rolldown/plugin-babel.
        // That makes plugin timing telemetry noisy in Docker/CI logs while not
        // indicating a build failure. Keep real correctness warnings enabled.
        pluginTimings: false,
      },
      output: {
        strictExecutionOrder: true,
        // Keep heavy chat/display dependencies off route chunks. Shiki stays lazy,
        // but splits by concern so one highlighter path cannot breach Vite's 500 kB
        // chunk-warning threshold.
        codeSplitting: {
          groups: [
            {
              name: 'cytoscape-core',
              test: /[\\/]node_modules[\\/]cytoscape[\\/]/,
            },
            {
              name: 'cytoscape-layout',
              test: /[\\/]node_modules[\\/](cytoscape-fcose|cose-base|layout-base)[\\/]/,
            },
            {
              name: 'assistant-stream',
              test: /[\\/]node_modules[\\/]assistant-stream[\\/]/,
            },
            {
              name: 'assistant-rendering',
              test: /[\\/]node_modules[\\/]@assistant-ui[\\/](react-markdown|react-syntax-highlighter)[\\/]/,
            },
            {
              name: 'assistant-ui',
              test: /[\\/]node_modules[\\/]@assistant-ui[\\/]/,
            },
            {
              name: 'markdown',
              test: /[\\/]node_modules[\\/](@types[\\/]hast|hast|hast-util-|mdast-util-|micromark|react-markdown|rehype-|remark-|unified|unist-util-|vfile)[\\/]/,
            },
            {
              name: 'shiki-core',
              test: /[\\/]node_modules[\\/](shiki|@shikijs[\\/](core|engine-javascript|primitive|types|vscode-textmate))[\\/]/,
            },
            {
              name: 'shiki-themes',
              test: /[\\/]node_modules[\\/]@shikijs[\\/]themes[\\/]/,
            },
            {
              name: 'shiki-lang-js',
              test: /[\\/]node_modules[\\/]@shikijs[\\/]langs[\\/]dist[\\/](java|type)script\.mjs$/,
            },
            {
              name: 'shiki-lang-web',
              test: /[\\/]node_modules[\\/]@shikijs[\\/]langs[\\/]dist[\\/](css|html|json|markdown|yaml)\.mjs$/,
            },
            {
              name: 'shiki-lang-tools',
              test: /[\\/]node_modules[\\/]@shikijs[\\/]langs[\\/]dist[\\/](bash|go|python|shellscript|sql)\.mjs$/,
            },
            {
              name: 'pdfjs-viewer',
              test: /[\\/]node_modules[\\/]pdfjs-dist[\\/]legacy[\\/]web[\\/]/,
            },
            {
              name: 'pdfjs',
              test: /[\\/]node_modules[\\/]pdfjs-dist[\\/]legacy[\\/]build[\\/]pdf\.mjs$/,
            },
            {
              name: 'editor-prosemirror',
              test: /[\\/]node_modules[\\/]prosemirror-[^\\/]+[\\/]/,
            },
          ],
        },
      },
    },
  },
});
