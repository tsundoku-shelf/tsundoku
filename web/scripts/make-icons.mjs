// Renders the PNG app icons from the shapes of public/favicon.svg. Run with `node scripts/make-icons.mjs`
// (needs the `playwright` package and a Chromium; the output is committed, so this is only for changes).
import { createRequire } from 'node:module'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const require = createRequire(import.meta.url)
const { chromium } = require('playwright')
const out = join(dirname(fileURLToPath(import.meta.url)), '..', 'public')

const BG = '#1b1a22'
const books = `<rect x="14" y="40" width="36" height="8" rx="2" fill="#e8a87c"/><rect x="18" y="30" width="30" height="8" rx="2" fill="#c38d9e"/><rect x="16" y="20" width="32" height="8" rx="2" fill="#41b3a3"/>`
/** `radius` rounds the background (0 = full bleed); `scale` enlarges the books around the centre. */
const svg = (radius, scale) =>
  `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 64 64"><rect width="64" height="64" rx="${radius}" fill="${BG}"/><g transform="translate(32 34) scale(${scale}) translate(-32 -34)">${books}</g></svg>`

const icons = [
  ['icon-192.png', 192, svg(14, 1)],
  ['icon-512.png', 512, svg(14, 1)],
  // Maskable: full bleed, books inside the central safe zone (a circle of 80% of the width).
  ['icon-maskable-512.png', 512, svg(0, 1.1)],
  // iOS rounds the corners itself and turns transparency black, so it is full bleed too.
  ['apple-touch-icon.png', 180, svg(0, 1.1)],
]

const browser = await chromium.launch()
for (const [name, size, markup] of icons) {
  const page = await browser.newPage({ viewport: { width: size, height: size } })
  await page.setContent(`<style>html,body{margin:0;background:transparent}svg{display:block;width:${size}px;height:${size}px}</style>${markup}`)
  await page.screenshot({ path: join(out, name), omitBackground: true })
  await page.close()
  console.log('wrote', name)
}
await browser.close()
