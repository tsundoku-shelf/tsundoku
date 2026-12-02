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
  // The book's own scripts never run (the CSP forbids them anyway).
  book.transformTarget?.addEventListener('load', (e) => {
    const d = (e as CustomEvent<{ isScript: boolean; allow: boolean }>).detail
    if (d.isScript) d.allow = false
  })
  return book
}
