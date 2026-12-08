// lirik's service worker: just enough for the app to install as a PWA.
// It caches nothing (what plays is live by nature) and only steps in when a
// page cannot be reached at all, to say so instead of the browser's error.
// API calls, the live streams and the Spotify SDK never pass through it.
const OFFLINE = `<!doctype html><html lang="ru"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>lirik</title><style>html{color-scheme:dark;background:#0b090f;color:#eee;font:16px system-ui,sans-serif}
body{display:grid;place-content:center;min-height:100vh;margin:0;text-align:center;gap:12px;padding:24px}
button{font:inherit;padding:10px 18px;border-radius:999px;border:0;background:#eee;color:#0b090f;font-weight:600}</style>
<h1 style="margin:0;font-size:22px">lirik сейчас недоступен</h1><p style="margin:0;opacity:.7">Нет связи с сервером. Проверь сеть или что lirik запущен.</p>
<p><button onclick="location.reload()">Попробовать снова</button></p></html>`

self.addEventListener('install', () => self.skipWaiting())
self.addEventListener('activate', (e) => e.waitUntil(self.clients.claim()))
self.addEventListener('fetch', (e) => {
  if (e.request.mode !== 'navigate') return
  e.respondWith(fetch(e.request).catch(() => new Response(OFFLINE, { status: 503, headers: { 'content-type': 'text/html; charset=utf-8' } })))
})
