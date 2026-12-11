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
  await api(page, 'PATCH', '/auth/me', { theme, color_mode: mode, language: 'en' })
  await page.evaluate(([t, m]) => { localStorage.setItem('tsundoku.theme', t); localStorage.setItem('tsundoku.mode', m) }, [theme, mode])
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

const booksOnly = async (p) => { await p.getByRole('button', { name: 'Books', exact: true }).click(); await settle(p, 1500) }

async function shot(page, name, { path, wait = 2500, before, clip }) {
  await page.goto(base + path)
  await page.waitForLoadState('networkidle')
  await settle(page, wait)
  if (before) await before(page)
  await page.screenshot({ path: `${out}/${name}.png`, clip })
  console.log('shot', name)
}

;(async () => {
  const browser = await chromium.launch()
  const desktop = { width: 1440, height: 900 }
  let { page } = await open(browser, { theme: 'papier', mode: 'light', ...desktop })
  const id = await ids(page)
  const want = (n) => !only || only === n
  const turn = async (p, n) => { for (let i = 0; i < n; i++) { await p.keyboard.press('ArrowRight'); await settle(p, 1200) } }

  if (want('shelf-paper')) await shot(page, 'shelf-paper', { path: '/library', before: booksOnly })
  if (want('series')) await shot(page, 'series', { path: `/series/${id.series['Little Nemo in Slumberland']}` })
  if (want('book')) await shot(page, 'book', { path: `/book/${id.books['Journey to the Centre of the Earth']}`, clip: { x: 0, y: 0, width: 1440, height: 580 } })
  if (want('reader-book')) {
    await shot(page, 'reader-book', { path: `/read/${id.books['Sense and Sensibility']}`, before: async (p) => {
      await turn(p, 3); await p.mouse.click(720, 450); await settle(p, 1000)
    } })
  }
  if (want('reader-comic')) {
    await api(page, 'PUT', '/reader/settings/type:comics', { pages: 'single' })
    const vol = id.books['Sunday Pages 1906']
    await shot(page, 'reader-comic', { path: `/read/${vol}`, wait: 3500, before: async (p) => { await settle(p, 1500) } })
  }
  await page.context().close()

  if (want('shelf-ink-dark')) {
    ;({ page } = await open(browser, { theme: 'tusche', mode: 'dark', ...desktop }))
    await shot(page, 'shelf-ink-dark', { path: '/library', before: booksOnly })
    await page.context().close()
  }
  if (want('phone')) {
    ;({ page } = await open(browser, { theme: 'papier', mode: 'light', width: 390, height: 844, mobile: true }))
    await shot(page, 'phone', { path: '/library' })
    await page.context().close()
  }
  await browser.close()
})()
