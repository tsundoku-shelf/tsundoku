// The PDF outline (bookmarks) as the flat list the contents panel shows.
import type { FlatToc } from '../book/controller'
import type { PdfDoc } from './document'

type OutlineItem = { title: string; dest: string | unknown[] | null; items?: OutlineItem[] }

export type Outline = {
  items: FlatToc[]
  /** Destinations of entries whose page is not known yet (big documents), by entry id. */
  dests: Map<number, unknown>
}

/** Page of an entry (reads it when it is not known yet); null when the destination cannot be resolved. */
export const pageOfEntry = (doc: PdfDoc, outline: Outline, it: FlatToc): Promise<number | null> =>
  it.index > 0 ? Promise.resolve(it.index) : doc.destPage(outline.dests.get(it.id))

/** The entry with its page filled in. */
export const withPage = (doc: PdfDoc, it: FlatToc, n: number): FlatToc => ({ ...it, href: `page:${n}`, index: n, fraction: (n - 1) / doc.total })

/**
 * The outline as a flat list in outline order. For small documents only entries that point to a page
 * are listed, `href` is `page:<n>`, `fraction` the progress at the start of that page ((n - 1) / pages),
 * `index` the page number. For big documents finding the pages would read the whole file, so all
 * entries are listed with `index` 0 and `fraction` -1 and are resolved when picked.
 */
export async function loadOutline(doc: PdfDoc): Promise<Outline> {
  const root = (await doc.proxy.getOutline().catch(() => null)) as OutlineItem[] | null
  const dests = new Map<number, unknown>()
  if (!root) return { items: [], dests }
  const flat: { title: string; depth: number; dest: OutlineItem['dest'] }[] = []
  const walk = (items: OutlineItem[], depth: number) => {
    for (const it of items) {
      flat.push({ title: it.title, depth, dest: it.dest })
      if (it.items?.length) walk(it.items, depth + 1)
    }
  }
  walk(root, 0)
  if (!doc.eager) {
    const items = flat.filter((f) => f.dest).map((f, id) => ({ id, label: f.title.trim(), href: 'dest:', depth: f.depth, index: 0, fraction: -1 }))
    flat.filter((f) => f.dest).forEach((f, id) => dests.set(id, f.dest))
    return { items, dests }
  }
  const pages: (number | null)[] = []
  for (let i = 0; i < flat.length; i += 16) {
    const chunk = flat.slice(i, i + 16)
    pages.push(...(await Promise.all(chunk.map((f) => (f.dest ? doc.destPage(f.dest) : Promise.resolve(null))))))
  }
  const out: FlatToc[] = []
  flat.forEach((f, i) => {
    const n = pages[i]
    if (n === null) return
    out.push({ id: out.length, label: f.title.trim(), href: `page:${n}`, depth: f.depth, index: n, fraction: (n - 1) / doc.total })
  })
  return { items: out, dests }
}

/** The entry the reader is in at `page`: the last one starting at or before it (outlines are not always sorted). */
export function currentEntry(toc: FlatToc[], page: number): FlatToc | null {
  let best: FlatToc | null = null
  for (const it of toc) if (it.index > 0 && it.index <= page && (!best || it.index >= best.index)) best = it
  return best
}

