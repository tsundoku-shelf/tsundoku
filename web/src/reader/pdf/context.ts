import { createContext, useContext } from 'react'
import type { PdfDoc } from './document'
import type { PdfLib } from './pdfjs'
import type { PageRenderer } from './render'

export type PdfCtx = {
  lib: PdfLib
  doc: PdfDoc
  renderer: PageRenderer
  /** Internal links jump to a page. */
  goto: (page: number) => void
}

export const PdfContext = createContext<PdfCtx | null>(null)

export function usePdf(): PdfCtx {
  const c = useContext(PdfContext)
  if (!c) throw new Error('PdfContext missing')
  return c
}
