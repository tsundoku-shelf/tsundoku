// Loads PDF.js on demand. This module is only imported by the PDF engine chunk; the library itself is
// a chunk of its own, and the worker is an asset served from our own origin (CSP: worker-src 'self').
import type { PDFDocumentProxy } from 'pdfjs-dist'
import workerUrl from 'pdfjs-dist/build/pdf.worker.min.mjs?url'

export type PdfLib = typeof import('pdfjs-dist')
export type { PDFDocumentProxy, PDFPageProxy, RenderTask } from 'pdfjs-dist'

let lib: Promise<PdfLib> | null = null

export function loadPdfjs(): Promise<PdfLib> {
  lib ??= import('pdfjs-dist').then((m) => {
    m.GlobalWorkerOptions.workerSrc = workerUrl
    return m
  })
  lib.catch(() => {
    lib = null // try again on the next open
  })
  return lib
}

/** Absolute URL of a folder of PDF.js data files (see the pdfjsData plugin in vite.config.ts). */
const data = (dir: string) => new URL(`${import.meta.env.BASE_URL}pdfjs/${dir}/`, window.location.href).href

/** Range loading: only the parts of the file that are needed are fetched, in small chunks. */
export async function openPdf(bookId: number, onProgress?: (loaded: number, total: number) => void): Promise<PDFDocumentProxy> {
  const pdfjs = await loadPdfjs()
  const task = pdfjs.getDocument({
    url: `/api/v1/books/${bookId}/file`,
    withCredentials: true,
    // Auto fetching only stays off when streaming is off too: otherwise the first request goes on
    // reading the whole file in the background.
    disableAutoFetch: true,
    disableStream: true,
    rangeChunkSize: 64 * 1024,
    cMapUrl: data('cmaps'),
    cMapPacked: true,
    standardFontDataUrl: data('standard_fonts'),
    wasmUrl: data('wasm'),
    // The CSP forbids eval and WebAssembly; the decoders fall back to their JavaScript versions.
    isEvalSupported: false,
    useWasm: false,
    enableScripting: false,
  } as Parameters<PdfLib['getDocument']>[0])
  if (onProgress) task.onProgress = (p: { loaded: number; total: number }) => onProgress(p.loaded, p.total)
  return task.promise
}

/** The standard font files PDF.js falls back to for fonts a PDF does not embed (see the pdfjsData plugin). */
const STANDARD_FONTS = [
  'FoxitDingbats.pfb', 'FoxitFixed.pfb', 'FoxitFixedBold.pfb', 'FoxitFixedBoldItalic.pfb', 'FoxitFixedItalic.pfb',
  'FoxitSerif.pfb', 'FoxitSerifBold.pfb', 'FoxitSerifBoldItalic.pfb', 'FoxitSerifItalic.pfb', 'FoxitSymbol.pfb',
  'LiberationSans-Bold.ttf', 'LiberationSans-BoldItalic.ttf', 'LiberationSans-Italic.ttf', 'LiberationSans-Regular.ttf',
]

/**
 * Loads the PDF.js library chunk, its worker and the standard fonts once, so that the service worker
 * keeps them and PDFs open offline later. Used when a PDF is saved for offline reading.
 */
export async function prefetchPdfjs(): Promise<void> {
  await loadPdfjs()
  const urls = [workerUrl, ...STANDARD_FONTS.map((f) => `${data('standard_fonts')}${f}`)]
  await Promise.all(urls.map((u) => fetch(u).then((r) => r.arrayBuffer(), () => undefined)))
}

export function isPasswordError(e: unknown): boolean {
  return typeof e === 'object' && e !== null && (e as { name?: string }).name === 'PasswordException'
}
