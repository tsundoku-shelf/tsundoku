#!/usr/bin/env node
// Builds a flat GitHub wiki folder from docs/.
//
// Usage: node scripts/wiki-sync/build.mjs <output-dir>
//
// Page naming (GitHub wiki pages are flat; file name = page, "-" shows as a space):
//   English   docs/admin/index.md          -> Admin-guide.md          (the page's H1)
//             docs/admin/installation.md   -> Admin-Installation.md   (section prefix + H1)
//             docs/user/library.md         -> User-Library.md
//             docs/kobo.md                 -> Reference-Kobo-sync.md
//   German    docs/de/admin/index.md       -> DE-Admin-Handbuch.md    (DE- + H1)
//             docs/de/admin/configuration.md -> DE-Admin-Konfiguration.md
//             docs/de/user/library.md      -> DE-Benutzer-Bibliothek.md
// The name is derived from the H1 of each page (punctuation removed, umlauts transliterated, spaces -> "-").
// Section index pages use the H1 as is. Section prefixes: Admin, User, Reference,
// DE-Admin, DE-Benutzer.
//
// Other things done here:
//   - the first H1 is dropped (the wiki shows the page name as the title)
//   - relative links between docs pages are rewritten to wiki page links (anchors kept)
//   - links to other repo files become absolute GitHub blob URLs
//   - docs/screenshots/* is copied to images/ and image paths are rewritten
//   - Home.md, _Sidebar.md and _Footer.md are generated; the sidebar order is read
//     from website/astro.config.mjs so that it matches the website
//   - a link to a missing file makes the script exit with status 1
import { readFileSync, writeFileSync, mkdirSync, readdirSync, copyFileSync, existsSync, statSync, rmSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..')
const docsDir = path.join(root, 'docs')
const repo = process.env.GITHUB_REPOSITORY || 'tsundoku-shelf/tsundoku'
const branch = 'main'
const gh = `https://github.com/${repo}`
const website = 'https://tsundoku-shelf.github.io/tsundoku/'
const sponsor = 'https://ko-fi.com/jeansy91'

const out = process.argv[2]
if (!out) {
  console.error('usage: build.mjs <output-dir>')
  process.exit(2)
}
const outDir = path.resolve(out)

const errors = []

// ---- ordering, parsed from the website config ----
const cfg = readFileSync(path.join(root, 'website/astro.config.mjs'), 'utf8')
const refMatch = cfg.match(/const reference = \[([\s\S]*?)\]/)
if (!refMatch) throw new Error('could not find `reference` list in website/astro.config.mjs')
const reference = [...refMatch[1].matchAll(/'([^']+)'/g)].map((m) => m[1])
const sidebarSrc = cfg.slice(cfg.indexOf('sidebar:'))
const adminSlugs = [...sidebarSrc.matchAll(/slug: 'admin(?:\/([^']+))?'/g)].map((m) => m[1] || 'index')
const userSlugs = [...sidebarSrc.matchAll(/slug: 'user(?:\/([^']+))?'/g)].map((m) => m[1] || 'index')

// ---- page table ----
function walk(dir) {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? (e.name === 'screenshots' ? [] : walk(path.join(dir, e.name))) : e.name.endsWith('.md') ? [path.join(dir, e.name)] : [],
  )
}
const h1Of = (text) => {
  let fence = false
  for (const line of text.split('\n')) {
    if (/^\s*(```|~~~)/.test(line)) fence = !fence
    else if (!fence && /^# /.test(line)) return line.slice(2).trim()
  }
  return null
}
const umlauts = { ä: 'ae', ö: 'oe', ü: 'ue', Ä: 'Ae', Ö: 'Oe', Ü: 'Ue', ß: 'ss' }
const slugify = (s) =>
  s.replace(/[äöüÄÖÜß]/g, (c) => umlauts[c]).replace(/[^\p{L}\p{N}\s-]/gu, '').trim().replace(/\s+/g, '-').replace(/-+/g, '-')

const prefixes = {
  '': 'Reference',
  admin: 'Admin',
  user: 'User',
  'de/admin': 'DE-Admin',
  'de/user': 'DE-Benutzer',
}
const pages = new Map() // abs path -> { rel, name, title, text }
const names = new Map()
for (const file of walk(docsDir)) {
  const rel = path.relative(docsDir, file).split(path.sep).join('/')
  const text = readFileSync(file, 'utf8')
  const title = h1Of(text)
  if (!title) {
    errors.push(`${rel}: no H1 found`)
    continue
  }
  const dir = path.posix.dirname(rel) === '.' ? '' : path.posix.dirname(rel)
  const isIndex = path.posix.basename(rel) === 'index.md'
  let name
  if (isIndex) name = (dir.startsWith('de/') ? 'DE-' : '') + slugify(title)
  else name = `${prefixes[dir] ?? errors.push(`${rel}: unknown section`)}-${slugify(title)}`
  if (names.has(name)) errors.push(`${rel}: page name "${name}" already used by ${names.get(name)}`)
  names.set(name, rel)
  pages.set(file, { rel, name, title, text })
}

// ---- link rewriting ----
const imageDir = path.join(docsDir, 'screenshots')
function rewriteUrl(url, fromFile, rel) {
  if (/^([a-z][a-z0-9+.-]*:|\/\/|#)/i.test(url)) return url // external, mailto, same-page anchor
  const m = url.match(/^([^#?]*)([?#].*)?$/)
  const target = m[1]
  const suffix = m[2] || ''
  if (!target) return url
  const abs = path.resolve(path.dirname(fromFile), decodeURI(target))
  if (!existsSync(abs)) {
    errors.push(`${rel}: broken link: ${url}`)
    return url
  }
  if (pages.has(abs)) return pages.get(abs).name + suffix
  if (abs.startsWith(imageDir + path.sep)) return 'images/' + path.basename(abs) + suffix
  const r = path.relative(root, abs).split(path.sep).join('/')
  if (r.startsWith('..')) {
    errors.push(`${rel}: link leaves the repository: ${url}`)
    return url
  }
  const kind = statSync(abs).isDirectory() ? 'tree' : 'blob'
  return `${gh}/${kind}/${branch}/${r}${suffix}`
}

function rewriteLine(line, fromFile, rel) {
  // inline links and images: [text](url) / ![alt](url "title")
  return line.replace(/(\]\()(<[^>]*>|[^)\s]+)((?:\s+"[^"]*")?\))/g, (_, a, url, c) => {
    const bare = url.startsWith('<') ? url.slice(1, -1) : url
    return a + rewriteUrl(bare, fromFile, rel) + c
  })
}

function convert(file, page) {
  const lines = page.text.replace(/\r\n/g, '\n').split('\n')
  const body = []
  let fence = false
  let droppedH1 = false
  for (const line of lines) {
    if (/^\s*(```|~~~)/.test(line)) {
      fence = !fence
      body.push(line)
      continue
    }
    if (fence) {
      body.push(line)
      continue
    }
    if (!droppedH1 && /^# /.test(line)) {
      droppedH1 = true
      continue
    }
    body.push(rewriteLine(line, file, page.rel))
  }
  const content = body.join('\n').replace(/^\n+/, '').replace(/\n+$/, '')
  const edit = `${gh}/edit/${branch}/docs/${page.rel}`
  return `${content}\n\n---\n\n*Edit this page: [docs/${page.rel}](${edit})*\n`
}

// ---- output ----
rmSync(outDir, { recursive: true, force: true })
mkdirSync(path.join(outDir, 'images'), { recursive: true })
for (const f of readdirSync(imageDir)) copyFileSync(path.join(imageDir, f), path.join(outDir, 'images', f))
for (const [file, page] of pages) writeFileSync(path.join(outDir, page.name + '.md'), convert(file, page))

// ---- Home, Sidebar, Footer ----
const byRel = new Map([...pages.values()].map((p) => [p.rel, p]))
const link = (rel) => {
  const p = byRel.get(rel)
  if (!p) {
    errors.push(`sidebar: missing page docs/${rel}`)
    return rel
  }
  return `[${p.title}](${p.name})`
}
// Section lists: the index page of a section is shown as "Overview"/"Übersicht" under the section heading.
const list = (prefix, slugs, overview = 'Overview') =>
  slugs
    .map((s) => {
      const rel = `${prefix}${s}.md`
      if (s === 'index') {
        const p = byRel.get(rel)
        if (p) return `- [${overview}](${p.name})`
      }
      return `- ${link(rel)}`
    })
    .join('\n')
const refList = reference.map((s) => `- ${link(`${s}.md`)}`).join('\n')

// English and German use the same structure: one heading per guide, a flat list below.
const sidebar = `**[Home](Home)**

**Admin guide**

${list('admin/', adminSlugs)}

**User guide**

${list('user/', userSlugs)}

**Reference**

${refList}

---

**Admin-Handbuch**

${list('de/admin/', adminSlugs, 'Übersicht')}

**Benutzerhandbuch**

${list('de/user/', userSlugs, 'Übersicht')}

**Referenz** (Englisch): siehe oben
`
writeFileSync(path.join(outDir, '_Sidebar.md'), sidebar)

writeFileSync(
  path.join(outDir, '_Footer.md'),
  `This wiki is generated from [docs/](${gh}/tree/${branch}/docs) in the repository; edit there. · [Website](${website}) · [Sponsor](${sponsor})\n\nDieses Wiki wird aus [docs/](${gh}/tree/${branch}/docs) im Repository erzeugt; Änderungen bitte dort vornehmen.\n`,
)

const home = `# Tsundoku

Tsundoku is a self-hosted library and reader for books, manga and comics. This wiki mirrors the documentation; the nicest way to read it is the [website](${website}).

- ${link('admin/index.md')}: install, configure and run Tsundoku
- ${link('user/index.md')}: using the library and the reader
- **Reference**: ${reference.map((s) => link(`${s}.md`)).join(', ')}

## Deutsch

Tsundoku ist eine selbst gehostete Bibliothek und ein Reader für Bücher, Manga und Comics. Dieses Wiki spiegelt die Dokumentation; am besten liest man sie auf der [Webseite](${website}).

- ${link('de/admin/index.md')}: installieren, konfigurieren und betreiben
- ${link('de/user/index.md')}: Bibliothek und Reader benutzen

Die Referenzseiten gibt es nur auf Englisch (siehe oben).

---

*This wiki is generated from \`docs/\`; do not edit it here. Source: [${repo}](${gh}) · [Sponsor](${sponsor})*
`
writeFileSync(path.join(outDir, 'Home.md'), home)

if (errors.length) {
  console.error(`wiki-sync: ${errors.length} problem(s):`)
  for (const e of errors) console.error('  - ' + e)
  process.exit(1)
}
console.log(`wiki-sync: wrote ${pages.size} pages + Home/_Sidebar/_Footer to ${outDir}`)
