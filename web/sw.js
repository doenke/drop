/*
 * Service Worker — nur fuer die App-Shell und das Installier-Angebot.
 *
 * Die Uebertragung selbst laeuft ueber die WebSocket-Verbindung; die faengt
 * ein Service Worker nicht ab und soll er auch nicht. Entsprechend wird hier
 * nichts von /ws, /api oder /auth angefasst.
 */

// VERSION muss bei jeder Änderung an einer SHELL-Datei mit hochgezählt
// werden. Sonst bleibt ein bereits installierter Service Worker unverändert
// (der Browser erkennt keine Byte-Änderung an dieser Datei), und wer schon
// eine ältere app.js im Cache hat, bekommt sie beim ersten Laden nach einem
// Deploy weiter zusammen mit dem neuen index.html ausgeliefert — genau das
// hat schon einmal zu einer leeren Seite geführt, weil altes JS auf ein
// inzwischen entferntes Element zugriff und die Ausführung abbrach.
const VERSION = 'drop-v4';

// Ablage für Inhalte aus dem Teilen-Menü, bis app.js sie in einen Raum
// geschickt hat. Eigener Cache, den das Aufräumen in 'activate' nicht anfasst;
// app.js liest ihn unter denselben Schlüsseln und löscht ihn nach dem Senden.
const SHARE_CACHE = 'drop-share';
const SHARE_META = '/__share/meta';
const SHARE_FILE = '/__share/file/';
const SHELL = [
  '/',
  '/static/app.js',
  '/static/i18n.js',
  '/static/style.css',
  '/static/theme.css',
  '/manifest.json',
  '/icons/icon.svg',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
];

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(VERSION)
      .then((cache) => cache.addAll(SHELL))
      .then(() => self.skipWaiting()),
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((keys) => Promise.all(keys
        .filter((k) => k !== VERSION && k !== SHARE_CACHE)
        .map((k) => caches.delete(k))))
      .then(() => self.clients.claim()),
  );
});

// receiveShare nimmt den POST aus dem Teilen-Menü an, legt alles im Browser ab
// und leitet auf die App weiter. Der Server bekommt die Inhalte so nie zu
// sehen; sie reisen erst über den WebSocket, sobald ein Raum steht.
async function receiveShare(request) {
  try {
    const form = await request.formData();
    const files = form.getAll('files').filter((f) => f instanceof File && (f.name || f.size));
    const meta = {
      title: String(form.get('title') || ''),
      text: String(form.get('text') || ''),
      url: String(form.get('url') || ''),
      files: files.map((f) => ({ name: f.name, type: f.type })),
    };
    // Ein neues Teilen ersetzt ein altes, das nie gesendet wurde.
    await caches.delete(SHARE_CACHE);
    const cache = await caches.open(SHARE_CACHE);
    await Promise.all(files.map((f, i) => cache.put(SHARE_FILE + i,
      new Response(f, { headers: { 'Content-Type': f.type || 'application/octet-stream' } }))));
    await cache.put(SHARE_META, new Response(JSON.stringify(meta),
      { headers: { 'Content-Type': 'application/json' } }));
  } catch (err) {
    // Lieber die App ohne Inhalt öffnen als eine Fehlerseite zeigen.
    return Response.redirect('/', 303);
  }
  return Response.redirect('/?share=1', 303);
}

self.addEventListener('fetch', (event) => {
  const request = event.request;
  const url = new URL(request.url);

  if (request.method === 'POST' && url.origin === self.location.origin && url.pathname === '/share') {
    event.respondWith(receiveShare(request));
    return;
  }
  if (request.method !== 'GET') return;

  if (url.origin !== self.location.origin) return;
  if (url.pathname.startsWith('/ws')
    || url.pathname.startsWith('/api')
    || url.pathname.startsWith('/auth')) {
    return;
  }

  // Navigationen zuerst aus dem Netz: nur so sieht man nach einem Deploy die
  // neue Shell. Offline bleibt die gecachte Startseite als Rueckfalloption.
  if (request.mode === 'navigate') {
    event.respondWith(
      fetch(request).catch(() => caches.match('/', { ignoreSearch: true })),
    );
    return;
  }

  // Statisches aus dem Cache ausliefern und im Hintergrund auffrischen.
  event.respondWith(
    caches.match(request).then((cached) => {
      const network = fetch(request).then((response) => {
        if (response && response.ok) {
          const copy = response.clone();
          caches.open(VERSION).then((cache) => cache.put(request, copy));
        }
        return response;
      }).catch(() => cached);
      return cached || network;
    }),
  );
});
