#!/usr/bin/env node
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import zlib from 'node:zlib';

const SKIP_COMPRESSED_EXTS = new Set([
  '.woff2',
  '.png',
  '.jpg',
  '.jpeg',
  '.ico',
  '.br',
  '.gz',
  '.mmdb',
  '.metadb',
  '.dat',
  '.webp',
  '.gif',
]);

const TEXT_EXTS = new Set([
  '.html',
  '.css',
  '.js',
  '.mjs',
  '.json',
  '.svg',
  '.frag',
  '.txt',
  '.md',
  '.xml',
  '.yaml',
  '.yml',
  '',
]);

const PRUNE_FILES = [
  'flutter.js.map',
  'canvaskit/wimp.js',
  'canvaskit/wimp.js.symbols',
  'canvaskit/wimp.wasm',
  'canvaskit/canvaskit.js.symbols',
  'canvaskit/chromium/canvaskit.js.symbols',
  'canvaskit/skwasm.js.symbols',
  'canvaskit/skwasm_heavy.js.symbols',
];

const PRUNE_DIRS = [
  'canvaskit/webparagraph',
];

function parseArgs(argv) {
  let src = null;
  let dst = null;
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === '--src' && i + 1 < argv.length) {
      src = argv[++i];
    } else if (arg === '--dst' && i + 1 < argv.length) {
      dst = argv[++i];
    } else if (arg === '--help' || arg === '-h') {
      console.log('Usage: node scripts/optimize-web.mjs --src <dir> [--dst <dir>]');
      process.exit(0);
    }
  }
  if (!src) {
    throw new Error('--src <dir> is required');
  }
  return { src: path.resolve(src), dst: dst ? path.resolve(dst) : null };
}

function walkFiles(rootDir) {
  const results = [];
  const stack = [rootDir];
  while (stack.length > 0) {
    const dir = stack.pop();
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      const fullPath = path.join(dir, entry.name);
      if (entry.isDirectory()) {
        stack.push(fullPath);
      } else if (entry.isFile()) {
        results.push(fullPath);
      }
    }
  }
  results.sort();
  return results;
}

function formatBytes(bytes) {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

function computeBuildId(targetDir) {
  const hashInputs = [
    'main.dart.wasm',
    'main.dart.js',
    'main.dart.mjs',
    'canvaskit/skwasm.wasm',
    'sqlite3.wasm',
    'assets/AssetManifest.bin',
  ];
  const hash = crypto.createHash('sha256');
  let included = 0;
  for (const rel of hashInputs) {
    const full = path.join(targetDir, rel);
    if (fs.existsSync(full) && fs.statSync(full).isFile()) {
      hash.update(rel);
      hash.update('\0');
      hash.update(fs.readFileSync(full));
      hash.update('\0');
      included++;
    }
  }
  if (included === 0) {
    throw new Error(`No build artifact inputs found in ${targetDir}`);
  }
  return hash.digest('hex').slice(0, 12);
}

function rewriteBootstrap(targetDir, buildId) {
  const bootstrapPath = path.join(targetDir, 'flutter_bootstrap.js');
  let text = fs.readFileSync(bootstrapPath, 'utf8');
  const pattern = /_flutter\.loader\.load\(\{\s*config:\s*\{\s*canvasKitBaseUrl:\s*new URL\("canvaskit\/",\s*document\.baseURI\)\.href\s*\}\s*\}\);/;
  const replacement = `_flutter.loader.load({\n  config: {\n    entrypointBaseUrl: new URL("_v/${buildId}/", document.baseURI).href,\n    canvasKitBaseUrl: new URL("_v/${buildId}/canvaskit/", document.baseURI).href,\n    assetBase: new URL("_v/${buildId}/", document.baseURI).href,\n    suppressMultithreadingWarning: true\n  }\n});`;
  if (!pattern.test(text)) {
    throw new Error(`Unexpected loader pattern in ${bootstrapPath}`);
  }
  text = text.replace(pattern, replacement);
  fs.writeFileSync(bootstrapPath, text, 'utf8');
}

function buildHeadPreloadScript(buildId) {
  return `  <script>
    (function() {
      var base = document.baseURI;
      var supportsWasm = false;
      try {
        supportsWasm =
          WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1,5,1,95,1,120,0])) &&
          WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1,5,1,96,0,1,123,3,2,1,0,10,10,1,8,0,65,0,253,15,253,98,11])) &&
          !WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1,4,1,96,0,0,2,23,1,14,119,97,115,109,58,106,115,45,115,116,114,105,110,103,4,99,97,115,116,0,0]), { builtins: ["js-string"] }) &&
          WebAssembly.validate(new Uint8Array([0,97,115,109,1,0,0,0,1,4,1,96,0,0,3,2,1,0,10,13,1,11,0,2,64,31,64,1,2,0,11,11,11]));
      } catch (_) {}
      function addLink(rel, href, asType, crossOrigin) {
        var link = document.createElement('link');
        link.rel = rel;
        link.href = new URL(href, base).href;
        if (asType) link.as = asType;
        if (crossOrigin) link.crossOrigin = crossOrigin;
        document.head.appendChild(link);
      }
      if (supportsWasm) {
        addLink('preload', '_v/${buildId}/main.dart.wasm', 'fetch', 'anonymous');
        addLink('preload', '_v/${buildId}/canvaskit/skwasm.wasm', 'fetch', 'anonymous');
        addLink('modulepreload', '_v/${buildId}/main.dart.mjs');
        addLink('modulepreload', '_v/${buildId}/canvaskit/skwasm.js');
      } else {
        addLink('preload', '_v/${buildId}/main.dart.js', 'script');
        addLink('preload', '_v/${buildId}/canvaskit/chromium/canvaskit.wasm', 'fetch', 'anonymous');
      }
      addLink('preload', 'sqlite3.wasm', 'fetch', 'anonymous');
    })();
  </script>`;
}

const SKELETON_STYLE = `  <style>
    :root {
      --sk-bg: #efedf0;
      --sk-sidebar: #e4e2e4;
      --sk-card: #fcf8f9;
      --sk-tone: #efedf0;
      --sk-bone: #e5e3e7;
      --sk-bone-hi: #f0eef2;
      --sk-selected: rgba(24, 28, 35, 0.08);
      --sk-primary: #007aff;
      --sk-wash: rgba(0, 122, 255, 0.11);
      --sk-wash-strong: rgba(0, 122, 255, 0.16);
      --sk-text: #181c23;
      --sk-sub: #5e626c;
      --sk-shadow: 0 0.5px 1px rgba(0, 0, 0, 0.05), 0 2px 6px rgba(0, 0, 0, 0.04), 0 12px 32px -6px rgba(0, 0, 0, 0.09);
    }
    @media (prefers-color-scheme: dark) {
      :root {
        --sk-bg: #131315;
        --sk-sidebar: #1b1b1e;
        --sk-card: #252628;
        --sk-tone: #323235;
        --sk-bone: #323235;
        --sk-bone-hi: #3f4046;
        --sk-selected: rgba(245, 245, 247, 0.08);
        --sk-primary: #2f83ff;
        --sk-wash: rgba(47, 131, 255, 0.14);
        --sk-wash-strong: rgba(47, 131, 255, 0.22);
        --sk-text: #f5f5f7;
        --sk-sub: #a6a7b1;
        --sk-shadow: 0 1px 2px rgba(0, 0, 0, 0.5), 0 10px 28px -6px rgba(0, 0, 0, 0.55);
      }
    }
    *, *::before, *::after { box-sizing: border-box; }
    html, body {
      margin: 0;
      padding: 0;
      width: 100%;
      height: 100%;
      background-color: var(--sk-bg);
      color: var(--sk-text);
      font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC", "Microsoft YaHei UI", "Microsoft YaHei", system-ui, sans-serif;
      -webkit-font-smoothing: antialiased;
      overflow: hidden;
    }
    #flclash-loader {
      position: fixed;
      inset: 0;
      display: flex;
      background: var(--sk-bg);
      z-index: 9999;
      transition: opacity 0.14s ease;
    }
    #flclash-loader.is-leaving {
      opacity: 0;
      pointer-events: none;
    }
    .sk-sidebar {
      width: 220px;
      flex: 0 0 220px;
      background: var(--sk-sidebar);
      display: flex;
      flex-direction: column;
      padding: 4px 0;
      user-select: none;
    }
    .sk-sidebar-top {
      padding: 2px 4px;
      display: flex;
      align-items: center;
    }
    .sk-toggle-btn {
      width: 40px;
      height: 40px;
      border-radius: 10px;
      display: grid;
      place-items: center;
      color: var(--sk-sub);
    }
    .sk-nav {
      margin-top: 8px;
      padding: 0 4px;
      display: flex;
      flex-direction: column;
    }
    .sk-nav-item {
      height: 40px;
      margin: 2px 0;
      padding: 0 8px;
      border-radius: 10px;
      display: flex;
      align-items: center;
      gap: 12px;
      position: relative;
      color: var(--sk-sub);
      font-size: 15px;
      line-height: 20px;
      white-space: nowrap;
    }
    .sk-nav-item.is-selected {
      background: var(--sk-selected);
      color: var(--sk-text);
      font-weight: 600;
    }
    .sk-nav-indicator {
      position: absolute;
      left: 0;
      top: 12px;
      width: 3px;
      height: 16px;
      border-radius: 999px;
      background: var(--sk-primary);
    }
    .sk-nav-svg {
      width: 22px;
      height: 22px;
      flex: none;
    }
    .sk-main {
      flex: 1;
      min-width: 0;
      height: 100%;
      display: flex;
      flex-direction: column;
      overflow: hidden;
    }
    .sk-appbar {
      height: 72px;
      flex: none;
      display: flex;
      align-items: center;
      justify-content: space-between;
      padding: 0 24px 0 16px;
    }
    .sk-page-title {
      margin: 0;
      font-size: 24px;
      line-height: 30px;
      font-weight: 600;
      color: var(--sk-text);
    }
    .sk-appbar-dot {
      width: 36px;
      height: 36px;
      border-radius: 999px;
      background: var(--sk-bone);
      animation: sk-pulse 1.5s ease-in-out infinite;
    }
    .sk-scroll {
      flex: 1;
      min-height: 0;
      padding: 6px 24px 24px 16px;
      overflow: hidden;
    }
    .sk-grid {
      max-width: 1808px;
      margin: 0 auto;
      height: 100%;
      display: grid;
      grid-template-columns: repeat(4, minmax(0, 1fr));
      grid-template-rows: 208px 64px 176px minmax(220px, 1fr);
      gap: 16px;
    }
    .sk-card {
      background: var(--sk-card);
      border-radius: 32px;
      box-shadow: var(--sk-shadow);
      padding: 20px 22px;
      min-width: 0;
      position: relative;
      overflow: hidden;
      display: flex;
      flex-direction: column;
    }
    .sk-span-2 { grid-column: span 2; }
    .sk-span-4 { grid-column: span 4; }
    .sk-row-flex {
      flex-direction: row;
      align-items: center;
      padding: 12px 18px;
      gap: 14px;
    }
    .sk-bottom-row {
      display: grid;
      grid-template-columns: 3fr 2fr;
      gap: 16px;
      min-height: 0;
    }
    .sk-hero-wave {
      position: absolute;
      right: -64px;
      top: -87px;
      width: 290px;
      height: 290px;
      border-radius: 46% 54% 49% 51% / 48% 45% 55% 52%;
      background: var(--sk-wash);
      pointer-events: none;
    }
    .sk-hero-btn {
      position: absolute;
      right: 22px;
      top: 50%;
      transform: translateY(-50%);
      width: 96px;
      height: 96px;
      border-radius: 999px;
      background: var(--sk-bone);
      opacity: 0.85;
      animation: sk-pulse 1.5s ease-in-out infinite;
    }
    .sk-bone {
      border-radius: 999px;
      background: linear-gradient(90deg, var(--sk-bone) 25%, var(--sk-bone-hi) 50%, var(--sk-bone) 75%);
      background-size: 200% 100%;
      animation: sk-shimmer 1.6s infinite;
      flex: none;
    }
    .sk-row { display: flex; align-items: center; gap: 8px; }
    .sk-between { justify-content: space-between; }
    .sk-col { display: flex; flex-direction: column; gap: 8px; }
    .sk-mt-auto { margin-top: auto; }
    .sk-hero-mid {
      margin-top: 22px;
      display: flex;
      align-items: center;
      gap: 14px;
    }
    .sk-avatar { width: 46px; height: 46px; border-radius: 999px; }
    .sk-circle-36 { width: 36px; height: 36px; border-radius: 999px; }
    .sk-circle-56 { width: 56px; height: 56px; border-radius: 999px; }
    .sk-soft-blue { background: var(--sk-wash-strong); animation: sk-pulse 1.5s ease-in-out infinite; }
    .sk-seg-track {
      flex: 1;
      height: 40px;
      display: grid;
      grid-template-columns: repeat(3, 1fr);
      gap: 8px;
    }
    .sk-seg-item {
      border-radius: 999px;
      background: var(--sk-tone);
    }
    .sk-seg-item.is-active {
      background: var(--sk-wash-strong);
    }
    .sk-switch-pill {
      margin-left: auto;
      width: 48px;
      height: 28px;
      border-radius: 999px;
      background: var(--sk-bone);
    }
    .sk-switch-pill.is-on {
      background: var(--sk-wash-strong);
    }
    .sk-lan-bar {
      margin-top: auto;
      height: 48px;
      border-radius: 20px;
      background: var(--sk-tone);
      padding: 0 14px;
      display: flex;
      align-items: center;
      gap: 10px;
    }
    .sk-svc-grid {
      margin-top: 16px;
      display: grid;
      grid-template-columns: repeat(2, 1fr);
      gap: 8px;
      flex: 1;
    }
    .sk-svc-cell {
      border-radius: 14px;
      background: var(--sk-tone);
    }
    .sk-progress {
      height: 8px;
      border-radius: 999px;
      background: var(--sk-tone);
      overflow: hidden;
      margin-top: auto;
    }
    .sk-progress-fill {
      width: 56%;
      height: 100%;
      border-radius: 999px;
      background: var(--sk-wash-strong);
    }
    .sk-center-empty {
      flex: 1;
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      gap: 12px;
    }
    .sk-status {
      position: fixed;
      right: 24px;
      bottom: 20px;
      display: inline-flex;
      align-items: center;
      gap: 8px;
      padding: 7px 13px;
      border-radius: 999px;
      background: var(--sk-card);
      box-shadow: var(--sk-shadow);
      color: var(--sk-sub);
      font-size: 12.5px;
      z-index: 10000;
    }
    .sk-spinner {
      width: 13px;
      height: 13px;
      border: 2px solid var(--sk-bone);
      border-top-color: var(--sk-primary);
      border-radius: 50%;
      animation: spin 0.8s linear infinite;
    }
    @media (max-width: 1040px) {
      .sk-grid {
        grid-template-columns: repeat(2, minmax(0, 1fr));
        grid-template-rows: 208px 64px 64px 176px 176px 260px;
      }
      .sk-span-4 { grid-column: span 2; }
      .sk-bottom-row { grid-template-columns: 1fr; }
    }
    @media (max-width: 760px) {
      .sk-sidebar { display: none; }
      .sk-scroll { padding: 4px 16px 18px; }
      .sk-appbar { padding: 0 16px; height: 60px; }
      .sk-grid {
        grid-template-columns: 1fr;
        grid-template-rows: auto;
      }
      .sk-span-2, .sk-span-4 { grid-column: span 1; }
    }
    @keyframes spin {
      to { transform: rotate(360deg); }
    }
    @keyframes sk-pulse {
      0%, 100% { opacity: 0.9; }
      50% { opacity: 0.5; }
    }
    @keyframes sk-shimmer {
      0% { background-position: 200% 0; }
      100% { background-position: -200% 0; }
    }
  </style>`;

const SKELETON_BODY = `  <div id="flclash-loader" aria-label="正在加载 FlClash">
    <aside class="sk-sidebar" aria-hidden="true">
      <div class="sk-sidebar-top">
        <div class="sk-toggle-btn">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
            <rect x="3" y="4" width="18" height="16" rx="3"></rect>
            <line x1="9" y1="4" x2="9" y2="20"></line>
          </svg>
        </div>
      </div>
      <nav class="sk-nav">
        <div class="sk-nav-item is-selected">
          <span class="sk-nav-indicator"></span>
          <svg class="sk-nav-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
            <rect x="4" y="4" width="6.5" height="6.5" rx="1.8"></rect>
            <rect x="13.5" y="4" width="6.5" height="6.5" rx="1.8"></rect>
            <rect x="4" y="13.5" width="6.5" height="6.5" rx="1.8"></rect>
            <rect x="13.5" y="13.5" width="6.5" height="6.5" rx="1.8"></rect>
          </svg>
          <span>仪表盘</span>
        </div>
        <div class="sk-nav-item">
          <svg class="sk-nav-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
            <circle cx="12" cy="12" r="9"></circle>
            <path d="M9.5 8v8M9.5 8l-2 2M14.5 16V8M14.5 16l2-2"></path>
          </svg>
          <span>请求</span>
        </div>
        <div class="sk-nav-item">
          <svg class="sk-nav-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
            <path d="M7 3.8h7.5L19 8.3V20a1.5 1.5 0 0 1-1.5 1.5h-10A1.5 1.5 0 0 1 6 20V5.3A1.5 1.5 0 0 1 7.5 3.8Z"></path>
            <line x1="9.5" y1="12" x2="15.5" y2="12"></line>
            <line x1="9.5" y1="15.5" x2="14" y2="15.5"></line>
          </svg>
          <span>配置</span>
        </div>
        <div class="sk-nav-item">
          <svg class="sk-nav-svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.85" stroke-linecap="round" stroke-linejoin="round">
            <rect x="4" y="7" width="16" height="12.5" rx="2.5"></rect>
            <path d="M9 7V5.2A1.2 1.2 0 0 1 10.2 4h3.6A1.2 1.2 0 0 1 15 5.2V7"></path>
            <line x1="4" y1="12" x2="20" y2="12"></line>
          </svg>
          <span>工具</span>
        </div>
      </nav>
    </aside>
    <main class="sk-main" aria-hidden="true">
      <div class="sk-appbar">
        <h1 class="sk-page-title">仪表盘</h1>
        <div class="sk-appbar-dot"></div>
      </div>
      <div class="sk-scroll">
        <div class="sk-grid">
          <section class="sk-card sk-span-2">
            <div class="sk-hero-wave"></div>
            <div class="sk-hero-btn"></div>
            <div class="sk-row">
              <div class="sk-bone" style="width: 48px; height: 14px;"></div>
              <div class="sk-bone" style="width: 66px; height: 22px;"></div>
            </div>
            <div class="sk-hero-mid">
              <div class="sk-bone sk-avatar"></div>
              <div class="sk-col" style="flex: 1;">
                <div class="sk-bone" style="width: 196px; height: 24px;"></div>
                <div class="sk-bone" style="width: 118px; height: 16px;"></div>
              </div>
            </div>
            <div class="sk-row sk-mt-auto" style="gap: 24px;">
              <div class="sk-bone" style="width: 68px; height: 14px;"></div>
              <div class="sk-bone" style="width: 180px; height: 14px;"></div>
            </div>
          </section>

          <section class="sk-card">
            <div class="sk-row sk-between">
              <div class="sk-bone" style="width: 56px; height: 14px;"></div>
              <div class="sk-bone" style="width: 68px; height: 12px;"></div>
            </div>
            <div class="sk-col" style="margin-top: 22px;">
              <div class="sk-bone" style="width: 96px; height: 32px; border-radius: 10px;"></div>
              <div class="sk-bone" style="width: 82px; height: 12px;"></div>
            </div>
          </section>

          <section class="sk-card">
            <div class="sk-row sk-between">
              <div class="sk-bone" style="width: 56px; height: 14px;"></div>
              <div class="sk-bone" style="width: 68px; height: 12px;"></div>
            </div>
            <div class="sk-col" style="margin-top: 22px;">
              <div class="sk-bone" style="width: 96px; height: 32px; border-radius: 10px;"></div>
              <div class="sk-bone" style="width: 82px; height: 12px;"></div>
            </div>
          </section>

          <section class="sk-card sk-span-2 sk-row-flex">
            <div class="sk-bone" style="width: 44px; height: 14px; margin-right: 4px;"></div>
            <div class="sk-seg-track">
              <div class="sk-seg-item is-active"></div>
              <div class="sk-seg-item"></div>
              <div class="sk-seg-item"></div>
            </div>
          </section>

          <section class="sk-card sk-row-flex">
            <div class="sk-circle-36 sk-soft-blue"></div>
            <div class="sk-col" style="gap: 6px;">
              <div class="sk-bone" style="width: 56px; height: 13px;"></div>
              <div class="sk-bone" style="width: 44px; height: 10px;"></div>
            </div>
            <div class="sk-switch-pill is-on"></div>
          </section>

          <section class="sk-card sk-row-flex">
            <div class="sk-circle-36 sk-bone"></div>
            <div class="sk-col" style="gap: 6px;">
              <div class="sk-bone" style="width: 56px; height: 13px;"></div>
              <div class="sk-bone" style="width: 44px; height: 10px;"></div>
            </div>
            <div class="sk-switch-pill"></div>
          </section>

          <section class="sk-card">
            <div class="sk-row sk-between">
              <div class="sk-bone" style="width: 68px; height: 14px;"></div>
              <div class="sk-bone" style="width: 18px; height: 18px;"></div>
            </div>
            <div class="sk-bone" style="width: 136px; height: 22px; margin-top: 14px;"></div>
            <div class="sk-lan-bar">
              <div class="sk-bone" style="width: 26px; height: 26px;"></div>
              <div class="sk-bone" style="width: 64px; height: 12px;"></div>
              <div class="sk-switch-pill" style="width: 38px; height: 22px;"></div>
            </div>
          </section>

          <section class="sk-card">
            <div class="sk-row sk-between">
              <div class="sk-bone" style="width: 52px; height: 14px;"></div>
              <div class="sk-bone" style="width: 14px; height: 14px;"></div>
            </div>
            <div class="sk-bone" style="width: 112px; height: 18px; margin-top: 16px;"></div>
          </section>

          <section class="sk-card">
            <div class="sk-row sk-between">
              <div class="sk-bone" style="width: 72px; height: 14px;"></div>
              <div class="sk-bone" style="width: 52px; height: 18px;"></div>
            </div>
            <div class="sk-svc-grid">
              <div class="sk-svc-cell"></div>
              <div class="sk-svc-cell"></div>
              <div class="sk-svc-cell"></div>
              <div class="sk-svc-cell"></div>
            </div>
          </section>

          <section class="sk-card">
            <div class="sk-row sk-between">
              <div class="sk-bone" style="width: 72px; height: 14px;"></div>
              <div class="sk-bone" style="width: 14px; height: 14px;"></div>
            </div>
            <div class="sk-bone" style="width: 84px; height: 24px; margin-top: 14px;"></div>
            <div class="sk-progress"><div class="sk-progress-fill"></div></div>
            <div class="sk-row" style="margin-top: 10px; gap: 14px;">
              <div class="sk-bone" style="width: 64px; height: 10px;"></div>
              <div class="sk-bone" style="width: 64px; height: 10px;"></div>
            </div>
          </section>

          <div class="sk-span-4 sk-bottom-row">
            <section class="sk-card">
              <div class="sk-row" style="gap: 8px;">
                <div class="sk-bone sk-soft-blue" style="width: 82px; height: 28px;"></div>
                <div class="sk-bone" style="width: 82px; height: 28px;"></div>
                <div class="sk-bone" style="width: 82px; height: 28px;"></div>
              </div>
              <div class="sk-bone" style="width: 100%; height: 12px; margin-top: 16px; opacity: 0.55;"></div>
              <div class="sk-center-empty">
                <div class="sk-bone" style="width: 76px; height: 12px; opacity: 0.65;"></div>
              </div>
            </section>

            <section class="sk-card">
              <div class="sk-row sk-between">
                <div class="sk-bone" style="width: 64px; height: 14px;"></div>
                <div class="sk-bone" style="width: 14px; height: 14px;"></div>
              </div>
              <div class="sk-center-empty">
                <div class="sk-circle-56 sk-bone"></div>
                <div class="sk-bone" style="width: 76px; height: 13px;"></div>
              </div>
            </section>
          </div>
        </div>
      </div>
    </main>
    <div class="sk-status">
      <span class="sk-spinner" aria-hidden="true"></span>
      <span>正在加载 FlClash...</span>
    </div>
  </div>`;

function rewriteIndexHtml(targetDir, buildId) {
  const indexPath = path.join(targetDir, 'index.html');
  let html = fs.readFileSync(indexPath, 'utf8');

  const styleRe = /  <style>[\s\S]*?<\/style>/;
  if (!styleRe.test(html)) {
    throw new Error(`Expected inline <style> block in ${indexPath}`);
  }
  html = html.replace(styleRe, `${SKELETON_STYLE}\n${buildHeadPreloadScript(buildId)}`);

  const firstFrameRe = /window\.addEventListener\('flutter-first-frame',\s*function\(\)\s*\{[\s\S]*?\}\);/;
  if (!firstFrameRe.test(html)) {
    throw new Error(`Expected flutter-first-frame listener in ${indexPath}`);
  }
  html = html.replace(
    firstFrameRe,
    `window.addEventListener('flutter-first-frame', function() {
      try { performance.mark('flclash-first-frame'); } catch (_) {}
      var loader = document.getElementById('flclash-loader');
      if (!loader) return;
      loader.classList.add('is-leaving');
      setTimeout(function() { loader.remove(); }, 140);
    });`
  );

  const loaderDivRe = /  <div id="flclash-loader">[\s\S]*?<\/div>\s*\n\s*<script src="flutter_bootstrap\.js" async><\/script>/;
  if (!loaderDivRe.test(html)) {
    throw new Error(`Expected #flclash-loader and flutter_bootstrap.js script in ${indexPath}`);
  }
  html = html.replace(
    loaderDivRe,
    `${SKELETON_BODY}\n  <script src="_v/${buildId}/flutter_bootstrap.js" async></script>`
  );

  fs.writeFileSync(indexPath, html, 'utf8');
}

function pruneUnusedFiles(targetDir) {
  let removedFiles = 0;
  let removedBytes = 0;
  for (const rel of PRUNE_FILES) {
    const full = path.join(targetDir, rel);
    if (fs.existsSync(full) && fs.statSync(full).isFile()) {
      removedBytes += fs.statSync(full).size;
      fs.rmSync(full, { force: true });
      removedFiles++;
    }
  }
  for (const rel of PRUNE_DIRS) {
    const full = path.join(targetDir, rel);
    if (fs.existsSync(full) && fs.statSync(full).isDirectory()) {
      for (const f of walkFiles(full)) {
        removedBytes += fs.statSync(f).size;
        removedFiles++;
      }
      fs.rmSync(full, { recursive: true, force: true });
    }
  }
  return { removedFiles, removedBytes };
}

function precompressAssets(targetDir) {
  let compressedCount = 0;
  let rawTotal = 0;
  let brTotal = 0;
  let gzTotal = 0;

  for (const fullPath of walkFiles(targetDir)) {
    const rel = path.relative(targetDir, fullPath).replace(/\\/g, '/');
    if (rel === '.build-id' || rel.startsWith('assets/assets/data/')) {
      continue;
    }
    const ext = path.extname(rel).toLowerCase();
    if (SKIP_COMPRESSED_EXTS.has(ext)) {
      continue;
    }
    const raw = fs.readFileSync(fullPath);
    if (raw.length < 256) {
      continue;
    }
    rawTotal += raw.length;

    const brMode = TEXT_EXTS.has(ext)
      ? zlib.constants.BROTLI_MODE_TEXT
      : zlib.constants.BROTLI_MODE_GENERIC;
    const brBuf = zlib.brotliCompressSync(raw, {
      params: {
        [zlib.constants.BROTLI_PARAM_MODE]: brMode,
        [zlib.constants.BROTLI_PARAM_QUALITY]: 11,
        [zlib.constants.BROTLI_PARAM_SIZE_HINT]: raw.length,
      },
    });
    if (brBuf.length < raw.length) {
      fs.writeFileSync(`${fullPath}.br`, brBuf);
      brTotal += brBuf.length;
    } else {
      brTotal += raw.length;
    }

    const gzBuf = zlib.gzipSync(raw, { level: 9 });
    if (gzBuf.length < raw.length) {
      fs.writeFileSync(`${fullPath}.gz`, gzBuf);
      gzTotal += gzBuf.length;
    } else {
      gzTotal += raw.length;
    }
    compressedCount++;
  }

  return { compressedCount, rawTotal, brTotal, gzTotal };
}

function main() {
  const { src, dst } = parseArgs(process.argv.slice(2));
  if (!fs.existsSync(src) || !fs.statSync(src).isDirectory()) {
    throw new Error(`Source directory does not exist: ${src}`);
  }
  const targetDir = dst || src;
  if (dst && dst !== src) {
    fs.rmSync(targetDir, { recursive: true, force: true });
    fs.cpSync(src, targetDir, { recursive: true });
  }

  const pruned = pruneUnusedFiles(targetDir);
  const buildId = computeBuildId(targetDir);
  fs.writeFileSync(path.join(targetDir, '.build-id'), `${buildId}\n`, 'utf8');
  rewriteBootstrap(targetDir, buildId);
  rewriteIndexHtml(targetDir, buildId);
  const stats = precompressAssets(targetDir);

  console.log(`Optimized web assets in ${targetDir}`);
  console.log(`  buildId:    ${buildId}`);
  console.log(`  pruned:     ${pruned.removedFiles} unused files (${formatBytes(pruned.removedBytes)})`);
  console.log(
    `  compressed: ${stats.compressedCount} files | raw ${formatBytes(stats.rawTotal)} -> brotli ${formatBytes(stats.brTotal)} (${((stats.brTotal / stats.rawTotal) * 100).toFixed(1)}%), gzip ${formatBytes(stats.gzTotal)} (${((stats.gzTotal / stats.rawTotal) * 100).toFixed(1)}%)`
  );
}

main();
