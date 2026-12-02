// Renders PDF pages to canvases for the reader. One renderer per document.
//  - Rendered pages are kept as canvases in a small LRU (6); views copy from them into their own
//    canvas, so a page can be shown in several places (resting spread, curl faces) at once.
//  - Requests carry a priority (0 current spread, 1 neighbours); at most two pages render at a time,
//    stale requests are cancelled, and thumbnails only render while no page is waiting.
//  - The pixel count of a canvas is capped (phones run out of memory beyond ~16 MP).
import type { PDFPageProxy, RenderTask } from './pdfjs'
import type { PdfDoc } from './document'

export type Entry = { canvas: HTMLCanvasElement; pxW: number }
export type Handle = { promise: Promise<Entry | null>; cancel: () => void; setPriority: (p: number) => void }

const MAX_PAGES = 6
const MAX_THUMBS = 60
const CONCURRENT = 2
/** Cap of the pixels of one canvas. */
export const MAX_PIXELS = 16_000_000
export const THUMB_PX = 240

/** Width in canvas pixels for a page shown at cssW x cssH, `factor` = device pixel ratio x zoom, within the pixel cap. */
export function pixelWidth(cssW: number, cssH: number, factor: number): number {
  let w = cssW * factor
  const h = cssH * factor
  if (w * h > MAX_PIXELS) w *= Math.sqrt(MAX_PIXELS / (w * h))
  return Math.max(16, Math.ceil(w / 32) * 32)
}

type Waiter = { prio: number; resolve: (e: Entry | null) => void }
type Job = { key: string; n: number; thumb: boolean; pxW: number; waiters: Set<Waiter>; running: boolean; gen: number; task: RenderTask | null; order: number }

const isCancel = (e: unknown) => typeof e === 'object' && e !== null && (e as { name?: string }).name === 'RenderingCancelledException'

export class PageRenderer {
  private cache = new Map<string, Entry>()
  private jobs = new Map<string, Job>()
  private counter = 0
  private dead = false

  private doc: PdfDoc

  constructor(doc: PdfDoc) {
    this.doc = doc
  }

  getPage(n: number): Promise<PDFPageProxy> {
    return this.doc.proxy.getPage(n)
  }

  request(n: number, pxW: number, prio: number, thumb = false): Handle {
    const key = `${thumb ? 't' : 'p'}${n}`
    const hit = this.cache.get(key)
    if (hit && hit.pxW >= pxW * 0.98) {
      this.cache.delete(key)
      this.cache.set(key, hit)
      return { promise: Promise.resolve(hit), cancel() {}, setPriority() {} }
    }
    let job = this.jobs.get(key)
    if (job && job.pxW < pxW * 0.98) {
      // A sharper version is wanted than the one being drawn: start over at the new size.
      job.pxW = pxW
      if (job.running) {
        job.gen++
        job.task?.cancel()
      }
    }
    if (!job) {
      job = { key, n, thumb, pxW, waiters: new Set(), running: false, gen: 0, task: null, order: this.counter++ }
      this.jobs.set(key, job)
    }
    const j = job
    const waiter: Waiter = { prio, resolve: () => {} }
    const promise = new Promise<Entry | null>((resolve) => {
      waiter.resolve = resolve
    })
    j.waiters.add(waiter)
    this.pump()
    return {
      promise,
      cancel: () => {
        if (!j.waiters.delete(waiter)) return
        waiter.resolve(null)
        // A view that re-requests in the same commit (priority change) keeps the job alive.
        queueMicrotask(() => this.drop(j))
      },
      setPriority: (p) => {
        waiter.prio = p
        this.pump()
      },
    }
  }

  private drop(j: Job) {
    if (j.waiters.size > 0 || this.jobs.get(j.key) !== j) return
    this.jobs.delete(j.key)
    j.gen++
    j.task?.cancel()
  }

  private pump() {
    if (this.dead) return
    const all = [...this.jobs.values()]
    const running = all.filter((j) => j.running)
    let pages = running.filter((j) => !j.thumb).length
    let thumbs = running.length - pages
    const queued = all
      .filter((j) => !j.running && j.waiters.size > 0)
      .sort((a, b) => Number(a.thumb) - Number(b.thumb) || prioOf(a) - prioOf(b) || a.order - b.order)
    const pagesWaiting = queued.some((j) => !j.thumb)
    for (const j of queued) {
      if (j.thumb) {
        if (pages > 0 || pagesWaiting || thumbs >= 1) continue
        thumbs++
      } else {
        if (pages >= CONCURRENT) continue
        pages++
      }
      void this.run(j)
    }
  }

  private async run(j: Job) {
    j.running = true
    const gen = j.gen
    try {
      const page = await this.getPage(j.n)
      if (j.gen !== gen || this.dead) return
      const base = page.getViewport({ scale: 1 })
      const viewport = page.getViewport({ scale: j.pxW / base.width })
      const canvas = document.createElement('canvas')
      canvas.width = Math.max(1, Math.round(viewport.width))
      canvas.height = Math.max(1, Math.round(viewport.height))
      const task = page.render({ canvas, viewport, background: '#ffffff' })
      j.task = task
      await task.promise
      if (j.gen !== gen || this.dead) return
      const entry: Entry = { canvas, pxW: canvas.width }
      this.store(j.key, entry)
      this.jobs.delete(j.key)
      for (const w of j.waiters) w.resolve(entry)
      j.waiters.clear()
    } catch (e) {
      if (j.gen !== gen || isCancel(e)) return
      console.warn('page render failed', j.n, e)
      this.jobs.delete(j.key)
      for (const w of j.waiters) w.resolve(null)
      j.waiters.clear()
    } finally {
      j.running = false
      j.task = null
      this.pump()
    }
  }

  private store(key: string, entry: Entry) {
    const old = this.cache.get(key)
    if (old) free(old.canvas)
    this.cache.delete(key)
    this.cache.set(key, entry)
    const thumb = key[0] === 't'
    const max = thumb ? MAX_THUMBS : MAX_PAGES
    const same = [...this.cache.keys()].filter((k) => (k[0] === 't') === thumb)
    for (let i = 0; i < same.length - max; i++) {
      free(this.cache.get(same[i])!.canvas)
      this.cache.delete(same[i])
    }
  }

  destroy() {
    this.dead = true
    for (const j of this.jobs.values()) {
      j.gen++
      j.task?.cancel()
      for (const w of j.waiters) w.resolve(null)
    }
    this.jobs.clear()
    for (const e of this.cache.values()) free(e.canvas)
    this.cache.clear()
  }
}

const prioOf = (j: Job) => Math.min(...[...j.waiters].map((w) => w.prio))

/** Gives the canvas memory back (a view may just be copying from it, so not right away). */
function free(c: HTMLCanvasElement) {
  setTimeout(() => {
    c.width = 0
    c.height = 0
  }, 1500)
}
