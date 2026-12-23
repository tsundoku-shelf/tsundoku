import { readdirSync, readFileSync, statSync } from 'node:fs'
import { extname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import react from '@vitejs/plugin-react'
import { defineConfig, type Plugin } from 'vite'
import { VitePWA } from 'vite-plugin-pwa'

/**
 * Data files PDF.js loads at run time (CMaps for CJK fonts, the standard 14 fonts, the JS fallbacks
 * of the JBIG2 and JPEG 2000 decoders), served from our own origin under /pdfjs/ so that the CSP
 * (script-src 'self', no wasm) holds. The .wasm files, the ICC profile (needs wasm) and the PDF
 * scripting engine are left out on purpose; the reader opens documents with `useWasm: false`.
 */
function pdfjsData(): Plugin {
  const root = fileURLToPath(new URL('./node_modules/pdfjs-dist/', import.meta.url))
  const dirs = ['cmaps', 'standard_fonts', 'wasm']
  const wanted = (dir: string, name: string) => !(dir === 'wasm' && (name.endsWith('.wasm') || name.startsWith('quickjs')))
  const files = () => dirs.flatMap((d) => readdirSync(join(root, d)).filter((f) => wanted(d, f) && statSync(join(root, d, f)).isFile()).map((f) => `${d}/${f}`))
  return {
    name: 'tsundoku:pdfjs-data',
    configureServer(server) {
      server.middlewares.use('/pdfjs/', (req, res, next) => {
        const rel = decodeURIComponent((req.url ?? '').split('?')[0]).replace(/^\//, '')
        if (!files().includes(rel)) return next()
        res.setHeader('Content-Type', extname(rel) === '.js' ? 'text/javascript' : 'application/octet-stream')
        res.end(readFileSync(join(root, rel)))
      })
    },
    generateBundle() {
      for (const f of files()) this.emitFile({ type: 'asset', fileName: `pdfjs/${f}`, source: readFileSync(join(root, f)) })
    },
  }
}

export default defineConfig({
  plugins: [
    react(),
    pdfjsData(),
    VitePWA({
      // Own service worker (src/sw.ts): besides the app shell it serves downloaded books offline.
      strategies: 'injectManifest',
      srcDir: 'src',
      filename: 'sw.ts',
      registerType: 'autoUpdate',
      includeAssets: ['favicon.svg', 'theme-init.js', 'old-browser.js', 'old-browser.css', 'apple-touch-icon.png'],
      manifest: {
        id: '/',
        name: 'Tsundoku',
        short_name: 'Tsundoku',
        description: 'Your library for books, manga and comics',
        lang: 'en',
        theme_color: '#f7f5f0',
        background_color: '#f7f5f0',
        display: 'standalone',
        orientation: 'any',
        start_url: '/',
        scope: '/',
        categories: ['books'],
        icons: [
          { src: 'icon-192.png', sizes: '192x192', type: 'image/png', purpose: 'any' },
          { src: 'icon-512.png', sizes: '512x512', type: 'image/png', purpose: 'any' },
          { src: 'icon-maskable-512.png', sizes: '512x512', type: 'image/png', purpose: 'maskable' },
          { src: 'favicon.svg', sizes: 'any', type: 'image/svg+xml', purpose: 'any' },
        ],
        shortcuts: [
          {
            name: 'On this device',
            short_name: 'Offline',
            description: 'Books saved for offline reading',
            url: '/offline',
            icons: [{ src: 'icon-192.png', sizes: '192x192', type: 'image/png' }],
          },
        ],
      },
      injectManifest: {
        // PDF.js (library chunk and data files) is fetched on demand and kept by the service worker, not precached.
        globIgnores: ['pdfjs/**', 'assets/pdf-*.js', 'assets/pdf.worker*'],
      },
    }),
  ],
  server: {
    proxy: { '/api': 'http://localhost:8080' },
  },
})
