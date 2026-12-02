// One PDF page: the canvas, and on the current spread a text layer (reading aids, search highlights,
// selection) and the links of the page. Also the small page thumbnails.
import type { TextLayer } from 'pdfjs-dist'
import { memo, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { PageInfo } from '../types'
import { useSize } from '../useSize'
import { buildText, findAll, textItems, type TextItem } from './document'
import { usePdf } from './context'
import { pixelWidth, THUMB_PX } from './render'

type Props = {
  /** Layout page: only the number is used. */
  page: PageInfo
  /** Real size of the page in points. */
  w: number
  h: number
  half?: 'left' | 'right'
  /** On the spread being read: text layer and links, first in the render queue. */
  current: boolean
  /** Sharpness for the zoomed phone view: pixels per css pixel, on top of the device pixel ratio. */
  zoom: number
  /** Search text to highlight and which hit is the current one. */
  query: string
  focus: number | null
  /** Text selection mode: the text layer takes the pointer. */
  select: boolean
  /** Own page number under the page; without it the page gets the whole height. */
  numbers: boolean
}

export const PdfPage = memo(function PdfPage({ page, w, h, half, current, zoom, query, focus, select, numbers }: Props) {
  const n = page.n
  const area = useRef<HTMLDivElement>(null)
  const { w: aw, h: ah } = useSize(area)
  const fit = aw > 0 && ah > 0 && w > 0 && h > 0 ? Math.min(aw / w, ah / h) : 0
  const cssW = Math.floor(w * fit)
  const cssH = Math.floor(h * fit)
  const sheet = cssW > 0 && (
    <div className="pdf-sheet" style={{ width: cssW, height: cssH, left: Math.round((aw - cssW) / 2), top: Math.round((ah - cssH) / 2) }}>
      <PageCanvas n={n} cssW={cssW} cssH={cssH} current={current} zoom={current ? zoom : 1} />
      {current && <TextView n={n} cssW={cssW} query={query} focus={focus} select={select} />}
      {current && <Links n={n} cssW={cssW} cssH={cssH} />}
    </div>
  )
  const inner = (
    <>
      <div className={numbers ? 'cpage-img' : 'cpage-img cpage-img-full'} ref={area}>
        {sheet}
      </div>
      {numbers && <span className="cpage-num">{n}</span>}
    </>
  )
  if (!half) return <div className="cpage">{inner}</div>
  return (
    <div className="cpage cpage-half">
      <div className="cpage-wide" style={{ left: half === 'left' ? '0' : '-100%' }}>
        {inner}
      </div>
    </div>
  )
})

function PageCanvas({ n, cssW, cssH, current, zoom }: { n: number; cssW: number; cssH: number; current: boolean; zoom: number }) {
  const { t } = useTranslation()
  const { renderer } = usePdf()
  const canvas = useRef<HTMLCanvasElement>(null)
  const handle = useRef<{ setPriority: (p: number) => void } | null>(null)
  const prio = useRef(current ? 0 : 1)
  const dpr = typeof window === 'undefined' ? 1 : window.devicePixelRatio || 1
  const pxW = pixelWidth(cssW, cssH, dpr * zoom)

  useEffect(() => {
    prio.current = current ? 0 : 1
    handle.current?.setPriority(prio.current)
  }, [current])

  useEffect(() => {
    let alive = true
    const h = renderer.request(n, pxW, prio.current)
    handle.current = h
    void h.promise.then((e) => {
      const c = canvas.current
      if (!alive || !e || !c) return
      // Copy at the size asked for, so that a cached sharper render does not keep a big canvas alive.
      const ratio = Math.min(1, pxW / e.canvas.width)
      const tw = Math.max(1, Math.round(e.canvas.width * ratio))
      const th = Math.max(1, Math.round(e.canvas.height * ratio))
      if (c.width !== tw || c.height !== th) {
        c.width = tw
        c.height = th
      }
      const ctx = c.getContext('2d')
      ctx?.drawImage(e.canvas, 0, 0, tw, th)
    })
    return () => {
      alive = false
      h.cancel()
    }
  }, [renderer, n, pxW])

  // Give the memory back when the page goes away (Safari keeps canvases alive otherwise).
  useEffect(() => {
    const c = canvas.current
    return () => {
      if (c) {
        c.width = 0
        c.height = 0
      }
    }
  }, [])

  return <canvas ref={canvas} className="pdf-canvas" role="img" aria-label={t('reader.pdf.pageImage', { n })} />
}

type Layer = { divs: HTMLElement[]; items: TextItem[]; divsOriginal: string[] }

function TextView({ n, cssW, query, focus, select }: { n: number; cssW: number; query: string; focus: number | null; select: boolean }) {
  const { doc, lib, renderer } = usePdf()
  const box = useRef<HTMLDivElement>(null)
  const layer = useRef<Layer | null>(null)
  const [ready, setReady] = useState(0)

  useEffect(() => {
    const el = box.current
    if (!el) return
    let dead = false
    let tl: TextLayer | null = null
    void (async () => {
      const [pdfPage, content] = await Promise.all([renderer.getPage(n), doc.content(n)])
      if (dead) return
      const scale = cssW / pdfPage.getViewport({ scale: 1 }).width
      el.style.setProperty('--total-scale-factor', String(scale))
      tl = new lib.TextLayer({ textContentSource: content, container: el, viewport: pdfPage.getViewport({ scale }) })
      await tl.render()
      if (dead) return
      const items = textItems(content)
      layer.current = { divs: tl.textDivs, items, divsOriginal: tl.textContentItemsStr }
      setReady((r) => r + 1)
    })().catch((e: unknown) => {
      if (!dead) console.warn('text layer failed', n, e)
    })
    return () => {
      dead = true
      tl?.cancel()
      layer.current = null
      el.replaceChildren()
    }
  }, [doc, lib, renderer, n, cssW])

  useEffect(() => {
    highlight(layer.current, query, focus)
  }, [ready, query, focus])

  return <div ref={box} className="pdf-text" data-select={select} />
}

/** Marks the occurrences of `query` in the text layer (a mark inside the transparent text spans). */
function highlight(layer: Layer | null, query: string, focus: number | null) {
  if (!layer) return
  const { divs, items, divsOriginal } = layer
  divs.forEach((d, i) => {
    if (d.dataset.hl) {
      d.textContent = divsOriginal[i]
      delete d.dataset.hl
    }
  })
  if (!query || divs.length !== items.length) return
  const text = buildText(items)
  const found = findAll(text.str, query)
  if (found.length === 0) return
  const per = new Map<number, { a: number; b: number; m: number }[]>()
  found.forEach((s, m) => {
    const e = s + query.length
    for (let i = 0; i < items.length; i++) {
      if (text.starts[i] >= e) break
      if (text.ends[i] <= s) continue
      const a = Math.max(s, text.starts[i]) - text.starts[i]
      const b = Math.min(e, text.ends[i]) - text.starts[i]
      if (b > a) (per.get(i) ?? per.set(i, []).get(i)!).push({ a, b, m })
    }
  })
  for (const [i, ranges] of per) {
    const div = divs[i]
    const str = items[i].str
    div.textContent = ''
    let at = 0
    for (const r of ranges) {
      if (r.a > at) div.append(str.slice(at, r.a))
      const mark = document.createElement('mark')
      mark.className = r.m === focus ? 'pdf-hit cur' : 'pdf-hit'
      mark.textContent = str.slice(r.a, r.b)
      div.append(mark)
      at = r.b
    }
    if (at < str.length) div.append(str.slice(at))
    div.dataset.hl = '1'
  }
}

type LinkBox = { x: number; y: number; w: number; h: number; url?: string; page?: number }

/** Clickable areas of the links of a page: web links open in a new tab, internal ones jump. */
function Links({ n, cssW, cssH }: { n: number; cssW: number; cssH: number }) {
  const { t } = useTranslation()
  const { doc, renderer, goto } = usePdf()
  const [links, setLinks] = useState<LinkBox[]>([])

  useEffect(() => {
    let dead = false
    void (async () => {
      const pdfPage = await renderer.getPage(n)
      const annots = (await pdfPage.getAnnotations()) as { subtype?: string; rect?: number[]; url?: string; dest?: unknown }[]
      const vp = pdfPage.getViewport({ scale: cssW / pdfPage.getViewport({ scale: 1 }).width })
      const out: LinkBox[] = []
      for (const a of annots) {
        if (a.subtype !== 'Link' || !a.rect) continue
        const [x1, y1] = vp.convertToViewportPoint(a.rect[0], a.rect[1])
        const [x2, y2] = vp.convertToViewportPoint(a.rect[2], a.rect[3])
        const box = { x: Math.min(x1, x2), y: Math.min(y1, y2), w: Math.abs(x2 - x1), h: Math.abs(y2 - y1) }
        if (a.url) {
          if (/^(https?:|mailto:)/i.test(a.url)) out.push({ ...box, url: a.url })
        } else if (a.dest) {
          const page = await doc.destPage(a.dest)
          if (page !== null) out.push({ ...box, page })
        }
      }
      if (!dead) setLinks(out)
    })().catch(() => {})
    return () => {
      dead = true
      setLinks([])
    }
  }, [doc, renderer, n, cssW, cssH])

  if (links.length === 0) return null
  return (
    <div className="pdf-links">
      {links.map((l, i) => (
        <a
          key={i}
          className="pdf-link"
          style={{ left: l.x, top: l.y, width: l.w, height: l.h }}
          href={l.url ?? `#page-${l.page}`}
          aria-label={l.url ? t('reader.pdf.openLink', { url: l.url }) : t('reader.goToPage', { n: l.page })}
          {...(l.url ? { target: '_blank', rel: 'noopener noreferrer' } : {})}
          onClick={(e) => {
            if (l.url) return
            e.preventDefault()
            goto(l.page!)
          }}
        />
      ))}
    </div>
  )
}

/** A small preview of page n for the bottom bar, the scrub bubble and the page grid. */
export function PdfThumb({ n }: { n: number }) {
  const { renderer } = usePdf()
  const canvas = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    let alive = true
    const h = renderer.request(n, THUMB_PX, 2, true)
    void h.promise.then((e) => {
      const c = canvas.current
      if (!alive || !e || !c) return
      c.width = e.canvas.width
      c.height = e.canvas.height
      c.getContext('2d')?.drawImage(e.canvas, 0, 0)
    })
    return () => {
      alive = false
      h.cancel()
    }
  }, [renderer, n])
  return <canvas ref={canvas} className="pdf-thumb" aria-hidden="true" />
}
