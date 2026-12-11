// Takes the README screenshots from a running demo server.
//   node screenshots.js BASE_URL OUT_DIR [only]
// Needs Playwright (`require('playwright')`) with a Chromium. The server must be set up with
// setup_server.py (user demo).
const { chromium } = require('playwright')
const base = process.argv[2] || 'http://localhost:8099'
const out = process.argv[3] || './shots'
const only = process.argv[4]
const settle = (page, ms = 1500) => page.waitForTimeout(ms)

async function api(page, method, path, body) {
  return page.evaluate(async ([m, p, b]) => {
    const r = await fetch('/api/v1' + p, { method: m, headers: { 'Content-Type': 'application/json' }, body: b ? JSON.stringify(b) : undefined })
    if (!r.ok) throw new Error(`${m} ${p}: ${r.status} ${await r.text()}`) // e.g. an unknown JSON field makes the server reject the whole body
    return r.status === 204 ? null : r.json().catch(() => null)
  }, [method, path, body])
}

async function open(browser, { theme, mode, width, height, mobile }) {
  const ctx = await browser.newContext({
    viewport: { width, height }, deviceScaleFactor: mobile ? 2 : 1, isMobile: !!mobile, hasTouch: !!mobile,
    colorScheme: mode === 'dark' ? 'dark' : 'light', locale: 'en-US',
  })
  const page = await ctx.newPage()
  await page.goto(base + '/login')
  await page.waitForLoadState('networkidle')
  const r = await page.evaluate(async () => {
    const x = await fetch('/api/v1/auth/login', { method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username: 'demo', password: 'demo-library-2026' }) })
    return x.status
  })
  if (r !== 200) throw new Error('login failed: ' + r)
  await api(page, 'PATCH', '/auth/me', { theme, color_mode: mode })
  await page.evaluate(([t, m]) => { localStorage.setItem('tsundoku.theme', t); localStorage.setItem('tsundoku.mode', m) }, [theme, mode])
  page.expect = { theme, mode }
  return { ctx, page }
}

module.exports = { open, api, settle, base, out, only, chromium }

async function ids(page) {
  const out = { series: {}, books: {} }
  for (const lib of await api(page, 'GET', '/libraries')) {
    const items = (await api(page, 'GET', `/libraries/${lib.id}/items`)).items
    for (const it of items) {
      if (it.type === 'series') out.series[it.series.title] = it.series.id
      else out.books[it.book.title] = it.book.id
    }
    for (const sid of Object.values(out.series)) {
      const s = await api(page, 'GET', `/series/${sid}`)
      for (const b of s.books || s.volumes || []) out.books[b.title] = b.id
    }
  }
  return out
}

const tab = (name) => async (p) => { await p.getByRole('button', { name, exact: true }).click(); await settle(p, 1500) }

async function shot(page, name, { path, wait = 2500, before, clip }) {
  await page.goto(base + path)
  await page.waitForLoadState('networkidle')
  await settle(page, wait)
  // the theme must really be applied (user setting and cache both set; checked on the loaded page)
  const got = await page.evaluate(() => ({ theme: document.documentElement.dataset.theme, mode: document.documentElement.dataset.mode || 'light' }))
  if (got.theme !== page.expect.theme || got.mode !== page.expect.mode) throw new Error(`${name}: wrong theme ${JSON.stringify(got)}, wanted ${JSON.stringify(page.expect)}`)
  if (before) await before(page)
  await page.screenshot({ path: `${out}/${name}.png`, clip })
  console.log('shot', name)
}

// The two themes of every view: Paper (papier) and Ink (tusche). Light everywhere except where the dark
// Ink shelf looks best.
const THEMES = [
  { suffix: 'paper', theme: 'papier' },
  { suffix: 'ink', theme: 'tusche' },
]

;(async () => {
  const browser = await chromium.launch()
  const desktop = { width: 1440, height: 900 }
  const want = (n) => !only || only === n
  const turn = async (p, n) => { for (let i = 0; i < n; i++) { await p.keyboard.press('ArrowRight'); await settle(p, 1200) } }
  let id

  for (const { suffix, theme } of THEMES) {
    const dark = suffix === 'ink' ? 'dark' : 'light'
    let { page } = await open(browser, { theme, mode: 'light', ...desktop })
    id = id || await ids(page)
    const ink = suffix === 'ink'

    if (want('series')) await shot(page, `series-${suffix}`, { path: `/series/${id.series['Oz']}` })
    if (want('book')) await shot(page, `book-${suffix}`, { path: `/book/${id.books['The Hound of the Baskervilles']}`, clip: { x: 0, y: 0, width: 1440, height: 620 } })
    if (want('reader-book')) {
      await shot(page, `reader-book-${suffix}`, { path: `/read/${id.books['The Wonderful Wizard of Oz']}`, before: async (p) => {
        await turn(p, 3); await p.mouse.click(720, 450); await settle(p, 1000)
      } })
    }
    if (want('reader-manga')) {
      // Hokusai Manga vol. 4: a photographed double page, opened right to left. The files keep the
      // old reader-comic-* names too, because the project website uses them.
      await api(page, 'PUT', '/reader/settings/type:manga', { pages: 'double' })
      await shot(page, `reader-manga-${suffix}`, { path: `/read/${id.books['Volume 4 (1816)']}`, wait: 3500, before: async (p) => { await settle(p, 1500) } })
      require('fs').copyFileSync(`${out}/reader-manga-${suffix}.png`, `${out}/reader-comic-${suffix}.png`)
    }
    if (want('shelf-comics')) await shot(page, `shelf-comics-${suffix}`, { path: '/library', before: tab('Comics'), clip: { x: 0, y: 0, width: 1440, height: 500 } })
    await page.context().close()

    // the shelf and the phone: Paper in light mode, Ink in dark mode
    ;({ page } = await open(browser, { theme, mode: dark, ...desktop }))
    if (want('shelf')) {
      await shot(page, `shelf-${suffix}`, { path: '/library', before: tab('Books') })
      if (ink) require('fs').copyFileSync(`${out}/shelf-ink.png`, `${out}/shelf-ink-dark.png`) // name used by the project website
    }
    await page.context().close()
    if (want('phone')) {
      ;({ page } = await open(browser, { theme, mode: dark, width: 390, height: 844, mobile: true }))
      await shot(page, `phone-${suffix}`, { path: '/library', before: tab('Books') })
      await page.context().close()
    }
  }
  await browser.close()
})()
