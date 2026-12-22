// Opens an EPUB or MOBI/AZW3 file with foliate-js. Replaces the file-type dispatch of foliate's
// view.js (which would also pull in PDF.js, comic and FB2 support we do not use).
import type { Book, Section } from './foliate'
import { installSanitizer } from './sanitize'
import { findSecondCover } from './secondCover'

type ZipEntry = { filename: string; uncompressedSize: number; getData: (w: unknown, o?: unknown) => Promise<unknown> }

async function makeZipLoader(file: File) {
  const { configure, ZipReader, BlobReader, TextWriter, BlobWriter } = await import('../../vendor/foliate-js/vendor/zip.js')
  configure({ useWebWorkers: false })
  const reader = new ZipReader(new BlobReader(file))
  const entries: ZipEntry[] = await reader.getEntries()
  const map = new Map(entries.map((e) => [e.filename, e]))
  return {
    entries,
    loadText: (name: string) => (map.has(name) ? map.get(name)!.getData(new TextWriter()) : null),
    loadBlob: (name: string, type?: string) => (map.has(name) ? map.get(name)!.getData(new BlobWriter(type)) : null),
    getSize: (name: string) => map.get(name)?.uncompressedSize ?? 0,
  }
}

const startsWith = async (file: File, bytes: number[]) => {
  const a = new Uint8Array(await file.slice(0, bytes.length).arrayBuffer())
  return bytes.every((b, i) => a[i] === b)
}

/** Id and position of the cover page that is added in front of books which have a cover image but no cover page. */
export const COVER_ID = 'tsundoku:cover'
export const COVER_CFI = 'epubcfi(/6/0)'

/** A page counts as a picture page when it has at most this many non-whitespace characters besides its images. */
const PICTURE_PAGE_MAX_CHARS = 40

const safeDecode = (s: string) => {
  try {
    return decodeURI(s)
  } catch {
    return s
  }
}

const sameHref = (a: string, b: string) => a === b || safeDecode(a) === safeDecode(b)

/**
 * Looks at a section's document: when it shows a picture and hardly any text (a cover or title page made of an img or an
 * svg image), returns the picture's source attributes; otherwise null. `coverHref` is the manifest cover image: a page
 * that shows it is a picture page whatever text surrounds it.
 */
export function pictureOf(doc: Document, resolve: (src: string) => string, coverHref?: string): { hrefs: string[] } | null {
  const body = doc.body ?? doc.documentElement
  if (!body) return null
  const images = [...body.querySelectorAll('img, image')]
  const hrefs: string[] = []
  for (const el of images) {
    const src = el.getAttribute('src') ?? el.getAttribute('href') ?? el.getAttribute('xlink:href')
    if (!src || src.startsWith('data:')) continue
    try {
      hrefs.push(resolve(src))
    } catch {
      hrefs.push(src)
    }
  }
  if (!images.length) return null
  const copy = body.cloneNode(true) as Element
  copy.querySelectorAll('img, svg, image, script, style, title').forEach((e) => e.remove())
  const chars = (copy.textContent ?? '').replace(/\s+/g, '').length
  const showsCover = !!coverHref && hrefs.some((h) => sameHref(h, coverHref))
  return chars <= PICTURE_PAGE_MAX_CHARS || showsCover ? { hrefs } : null
}

/** A file of the book by its path, written as in the markup or decoded. */
export const loadHref = async (book: Book, href: string) => (await book.loadBlob?.(href)) ?? (await book.loadBlob?.(safeDecode(href))) ?? null

async function sameBytes(book: Book, a: string, b: string) {
  if (!book.loadBlob) return false
  const [x, y] = await Promise.all([loadHref(book, a), loadHref(book, b)])
  if (!x || !y || x.size !== y.size) return false
  const [bx, by] = await Promise.all([x.arrayBuffer(), y.arrayBuffer()])
  const u = new Uint8Array(bx)
  const v = new Uint8Array(by)
  return u.every((n, i) => n === v[i])
}

/**
 * Finds the book's own cover page among its first two linear sections (and the non-linear ones before them) and, when two
 * leading picture pages show the same picture, hides the second from the reading order. Returns the cover index.
 */
async function findCoverPage(book: Book): Promise<number | undefined> {
  const coverHref = book.resources?.cover?.href
  const picked: { index: number; hrefs: string[] }[] = []
  let linear = 0
  let cover: number | undefined
  for (let i = 0; i < book.sections.length && linear < 2; i++) {
    const s: Section = book.sections[i]
    if (s.linear !== 'no') linear++
    try {
      const doc = await s.createDocument()
      const p = pictureOf(doc, (src) => (s.resolveHref ? s.resolveHref(src) : src), coverHref)
      if (!p) {
        if (cover === undefined && s.linear !== 'no') break // a text page before any picture: no cover page
        continue
      }
      cover ??= i
      picked.push({ index: i, ...p })
    } catch {
      // unreadable section: leave it alone
    }
  }
  if (cover === undefined) return undefined
  const [a, b] = picked.filter((p) => book.sections[p.index].linear !== 'no')
  if (a && b && a.index === cover && a.hrefs.length === 1 && b.hrefs.length === 1) {
    try {
      if (sameHref(a.hrefs[0], b.hrefs[0]) || (await sameBytes(book, a.hrefs[0], b.hrefs[0]))) book.sections[b.index].linear = 'no'
    } catch {
      // keep both pages
    }
  }
  return cover
}

/**
 * Makes sure a book that has a cover starts with a page of its own for it. An EPUB usually only lists the cover image in
 * its manifest; then a section showing it is put in front of the spine and every index coming from the book is shifted.
 */
async function addCover(book: Book) {
  if (!book.getCover || !book.sections.length) return
  const first = book.sections.findIndex((s) => s.linear !== 'no')
  for (const m of book.landmarks ?? []) {
    if (!m.type.includes('cover')) continue
    try {
      const i = book.resolveHref(m.href)?.index
      if (i !== undefined && i >= 0 && i <= first) return void (book.coverIndex = i)
    } catch {
      // unresolvable landmark
    }
  }
  try {
    const own = await findCoverPage(book)
    if (own !== undefined) return void (book.coverIndex = own)
  } catch {
    // fall back to the synthetic cover page
  }
  let blob: Blob | null = null
  try {
    blob = (await book.getCover()) ?? null
  } catch {
    // no readable cover image
  }
  if (!blob || !blob.type.startsWith('image/')) return
  const cover = blob
  let url: string | null = null
  const html = () => {
    url ??= URL.createObjectURL(cover)
    return `<!doctype html><html><head><meta charset="utf-8"><title></title></head><body><div data-cover-spacer></div><img alt="" src="${url}"></body></html>`
  }
  let page: string | null = null
  const sections = book.sections
  const { resolveHref, resolveCFI } = book
  sections.unshift({
    id: COVER_ID,
    linear: 'yes',
    size: 0,
    cfi: COVER_CFI,
    load: async () => (page ??= URL.createObjectURL(new Blob([html()], { type: 'text/html' }))),
    unload: () => {
      if (page) URL.revokeObjectURL(page)
      page = null
    },
    createDocument: async () => new DOMParser().parseFromString(html(), 'text/html'),
  })
  book.resolveHref = (href) => {
    const r = resolveHref.call(book, href)
    return r && r.index >= 0 ? { ...r, index: r.index + 1 } : r
  }
  if (resolveCFI) {
    book.resolveCFI = (cfi) => {
      if (cfi === COVER_CFI) return { index: 0, anchor: () => 0 }
      const r = resolveCFI.call(book, cfi)
      return r && r.index >= 0 ? { ...r, index: r.index + 1 } : r
    }
  }
  book.coverIndex = 0
}

export class UnsupportedError extends Error {}

export async function openBook(file: File): Promise<Book> {
  let book: Book | undefined
  const zip = await startsWith(file, [0x50, 0x4b, 0x03, 0x04])
  if (zip) {
    const loader = await makeZipLoader(file)
    const { EPUB } = await import('../../vendor/foliate-js/epub.js')
    book = await new EPUB(loader).init()
  } else {
    const { isMOBI, MOBI } = await import('../../vendor/foliate-js/mobi.js')
    if (await isMOBI(file)) {
      const fflate = await import('../../vendor/foliate-js/vendor/fflate.js')
      book = await new MOBI({ unzlib: fflate.unzlibSync }).open(file)
    }
  }
  if (!book) throw new UnsupportedError('unsupported file type')
  if (book.rendition?.layout === 'pre-paginated') throw new UnsupportedError('fixed layout')
  await addCover(book)
  // Only EPUB files can have a page removed.
  if (zip) book.secondCover = await findSecondCover(book.sections, { coverIndex: book.coverIndex, coverId: COVER_ID, coverHref: book.resources?.cover?.href, picture: pictureOf })
  // The book's own scripts never run (the CSP forbids them anyway).
  book.transformTarget?.addEventListener('load', (e) => {
    const d = (e as CustomEvent<{ isScript: boolean; allow: boolean }>).detail
    if (d.isScript) d.allow = false
  })
  // Defence in depth: even without the CSP nothing active reaches the iframe (see sanitize.ts).
  if (book.transformTarget) installSanitizer(book.transformTarget)
  return book
}
