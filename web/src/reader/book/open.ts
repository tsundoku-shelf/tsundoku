// Opens an EPUB or MOBI/AZW3 file with foliate-js. Replaces the file-type dispatch of foliate's
// view.js (which would also pull in PDF.js, comic and FB2 support we do not use).
import type { Book } from './foliate'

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
  if (await startsWith(file, [0x50, 0x4b, 0x03, 0x04])) {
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
  // The book's own scripts never run (the CSP forbids them anyway).
  book.transformTarget?.addEventListener('load', (e) => {
    const d = (e as CustomEvent<{ isScript: boolean; allow: boolean }>).detail
    if (d.isScript) d.allow = false
  })
  return book
}
