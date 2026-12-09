// Service worker (vite-plugin-pwa, injectManifest). It precaches the app shell, falls back to
// index.html for navigations, keeps PDF.js and the fonts in runtime caches and answers the requests
// of downloaded books from the offline cache (see offline/shared.ts). It never adds anything to the
// offline cache on its own; only a download (offline/download.ts) does.
import { clientsClaim } from 'workbox-core'
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute, type PrecacheEntry } from 'workbox-precaching'
import { createPartialResponse } from 'workbox-range-requests'
import { NavigationRoute, registerRoute } from 'workbox-routing'
import { CacheFirst } from 'workbox-strategies'
import { OFFLINE_CACHE, offlineKind } from './offline/shared'

declare const self: ServiceWorkerGlobalScope & { __WB_MANIFEST: (string | PrecacheEntry)[] }

// A new version takes over at once (registerType autoUpdate); the page reloads when it changes.
void self.skipWaiting()
clientsClaim()

precacheAndRoute(self.__WB_MANIFEST)
cleanupOutdatedCaches()

// Navigations get the app shell, except the API.
registerRoute(new NavigationRoute(createHandlerBoundToURL('/index.html'), { denylist: [/^\/api\//] }))

// PDF.js (library chunk, worker and data files) is not precached; once it was loaded it stays for good.
registerRoute(
  ({ url }) => url.origin === self.location.origin && (url.pathname.startsWith('/pdfjs/') || /^\/assets\/pdf[-.].*\.m?js$/.test(url.pathname)),
  new CacheFirst({ cacheName: 'tsundoku-pdfjs-v1' }),
)

// Fonts are big and many; keep the ones that were used.
registerRoute(({ request }) => request.destination === 'font', new CacheFirst({ cacheName: 'tsundoku-fonts-v1' }))

const NETWORK_TIMEOUT = 3000

/** The network answer, or a rejection when it takes longer than `ms`. */
function fetchWithin(request: Request, ms: number): Promise<Response> {
  const ctl = new AbortController()
  const timer = setTimeout(() => ctl.abort(), ms)
  return fetch(new Request(request, { signal: ctl.signal })).finally(() => clearTimeout(timer))
}

// Downloaded books: binary data from the offline cache first (with Range support for the file), the
// JSON network first with a short timeout and the stored copy as fallback. Books that were not
// downloaded have no entry and go to the network untouched.
registerRoute(
  ({ request, url }) => request.method === 'GET' && url.origin === self.location.origin && offlineKind(url) !== null,
  async ({ request, url, event }) => {
    const kind = offlineKind(url)
    const cache = await caches.open(OFFLINE_CACHE)
    if (kind === 'binary') {
      const hit = await cache.match(url.href, { ignoreSearch: true, ignoreVary: true })
      if (!hit) return fetch(request)
      return request.headers.has('range') ? createPartialResponse(request, hit) : hit
    }
    const hit = await cache.match(url.href, { ignoreVary: true })
    if (!hit) return fetch(request)
    try {
      const res = await fetchWithin(request, NETWORK_TIMEOUT)
      if (res.ok) event.waitUntil(cache.put(url.href, res.clone()).catch(() => {}))
      return res.status >= 500 ? hit : res
    } catch {
      return hit
    }
  },
)
