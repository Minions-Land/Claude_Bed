// pwa/sw.js — Service Worker: enables Add to Home Screen and offline shell.
const CACHE = 'bridge-v1';
const ASSETS = [
  '/',
  '/index.html',
  '/app.js',
  '/pair.js',
  '/ws-client.js',
  '/terminal.js',
  '/chat.js',
  '/ansi.js',
  '/style.css',
  '/manifest.webmanifest',
  '/vendor/xterm.min.js',
  '/vendor/xterm.min.css',
  '/vendor/marked.min.js',
  '/vendor/highlight.min.js',
  '/vendor/highlight.min.css',
];

self.addEventListener('install', (e) => {
  e.waitUntil(
    caches.open(CACHE).then(c =>
      // Cache assets individually; failures don't abort install
      Promise.all(ASSETS.map(a => c.add(a).catch(() => null)))
    )
  );
  self.skipWaiting();
});

self.addEventListener('activate', (e) => {
  e.waitUntil(
    caches.keys().then(keys => Promise.all(
      keys.filter(k => k !== CACHE).map(k => caches.delete(k))
    ))
  );
  self.clients.claim();
});

self.addEventListener('fetch', (e) => {
  const url = new URL(e.request.url);
  // Never cache API / WebSocket endpoints.
  if (url.pathname.startsWith('/ws') ||
      url.pathname.startsWith('/pair')) return;
  if (e.request.method !== 'GET') return;
  e.respondWith(
    caches.match(e.request).then(hit => hit || fetch(e.request).then(res => {
      if (res && res.ok && res.type === 'basic') {
        const clone = res.clone();
        caches.open(CACHE).then(c => c.put(e.request, clone));
      }
      return res;
    }).catch(() => hit))
  );
});
