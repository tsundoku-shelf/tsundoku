// Full-text search over the pages of a PDF, page by page so that results arrive while it runs.
import type { SearchGroup } from '../book/controller'
import type { PdfDoc } from './document'
import { findAll } from './document'

const MAX_HITS = 500
const BATCH = 4

/**
 * Searches all pages for `query`. `alive` says whether this search is still wanted (a newer one
 * replaces it); results are reported per page (`labelOf` names the page), `hit.cfi` is `<page>:<nth hit on the page>`.
 */
export async function searchDoc(doc: PdfDoc, query: string, labelOf: (n: number) => string, alive: () => boolean, onGroup: (g: SearchGroup) => void, onProgress: (p: number) => void) {
  let hits = 0
  for (let from = 1; from <= doc.total && alive() && hits < MAX_HITS; from += BATCH) {
    const batch = await Promise.all(Array.from({ length: Math.min(BATCH, doc.total - from + 1) }, (_, k) => doc.text(from + k).catch(() => null)))
    for (let k = 0; k < batch.length && alive() && hits < MAX_HITS; k++) {
      const text = batch[k]
      if (!text) continue
      const at = findAll(text.str, query)
      if (at.length === 0) continue
      const n = from + k
      const room = MAX_HITS - hits
      const shown = at.slice(0, room)
      hits += shown.length
      onGroup({
        label: labelOf(n),
        index: n,
        hits: shown.map((pos, i) => ({
          cfi: `${n}:${i}`,
          excerpt: {
            pre: (pos > 40 ? '…' : '') + text.str.slice(Math.max(0, pos - 40), pos).trimStart(),
            match: text.str.slice(pos, pos + query.length),
            post: text.str.slice(pos + query.length, pos + query.length + 70).trimEnd(),
          },
        })),
      })
    }
    onProgress(Math.min(1, (from + BATCH - 1) / doc.total))
  }
}
