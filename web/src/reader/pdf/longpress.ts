// Long-press text selection for touch devices: a finger that rests (within SLOP px) for HOLD_MS over
// text of the current page's text layer selects the word under it and enters the selection mode.
// The text layer does not take the pointer outside of that mode (page turner and zoom own it), so the
// word is found by geometry instead of hit testing. Nothing here writes React state per frame.
import { useEffect, useRef, type RefObject } from 'react'
import { flushSync } from 'react-dom'

const HOLD_MS = 450
const SLOP = 10
const WORD = /[\p{L}\p{N}_'’-]/u

type Hit = { node: Text; start: number; end: number }

/** The word under a viewport point in the visible text layer, or null when the point is not on text. */
export function wordAt(root: ParentNode, x: number, y: number): Hit | null {
  const tol = 3
  let best: { node: Text; i: number; d: number } | null = null
  const range = document.createRange()
  for (const span of root.querySelectorAll<HTMLElement>('.turn-cell:not([inert]) .pdf-text span:not(.markedContent)')) {
    const b = span.getBoundingClientRect()
    if (x < b.left - tol || x > b.right + tol || y < b.top - tol || y > b.bottom + tol) continue
    const walk = document.createTreeWalker(span, NodeFilter.SHOW_TEXT)
    for (let n = walk.nextNode() as Text | null; n; n = walk.nextNode() as Text | null) {
      for (let i = 0; i < n.length; i++) {
        range.setStart(n, i)
        range.setEnd(n, i + 1)
        for (const r of range.getClientRects()) {
          const dx = Math.max(r.left - x, 0, x - r.right)
          const dy = Math.max(r.top - y, 0, y - r.bottom)
          const d = Math.hypot(dx, dy)
          if (d <= tol && (!best || d < best.d)) best = { node: n, i, d }
        }
      }
    }
  }
  if (!best) return null
  const { node, i } = best
  const s = node.data
  if (!WORD.test(s[i])) return /\s/.test(s[i]) ? null : { node, start: i, end: i + 1 }
  let a = i
  let b = i + 1
  while (a > 0 && WORD.test(s[a - 1])) a--
  while (b < s.length && WORD.test(s[b])) b++
  return { node, start: a, end: b }
}

type Opts = {
  /** The stage that contains the page turner. */
  box: RefObject<HTMLElement | null>
  /** Long press is allowed right now (not in a sheet or panel, not zoomed). */
  allowed: () => boolean
  /** Called when a long press found a word: enter the selection mode (called synchronously). */
  start: () => void
  /** The selection mode was entered by a long press and the selection is gone: leave it. */
  end: () => void
  /** Whether the selection mode currently was started by a long press. */
  active: () => boolean
  enabled: boolean
}

export function useLongPressSelect({ box, allowed, start, end, active, enabled }: Opts) {
  const A = useRef({ allowed, start, end, active })
  useEffect(() => {
    A.current = { allowed, start, end, active }
  })

  useEffect(() => {
    const el = box.current
    if (!el || !enabled) return
    let timer: ReturnType<typeof setTimeout> | undefined
    let id = -1
    let x0 = 0
    let y0 = 0
    let x = 0
    let y = 0
    let fired = 0
    const clear = () => {
      clearTimeout(timer)
      timer = undefined
      id = -1
    }

    const onDown = (e: PointerEvent) => {
      if (e.pointerType !== 'touch') return
      if (id !== -1) return clear() // a second finger: pinch, not a selection
      if (!A.current.allowed() || (e.target as HTMLElement).closest('button, a, input, select, textarea')) return
      id = e.pointerId
      x0 = x = e.clientX
      y0 = y = e.clientY
      timer = setTimeout(() => {
        const pid = id
        timer = undefined
        id = -1
        const hit = wordAt(el, x, y)
        if (!hit) return
        // The page turner drops its drag (no turn, no tap); the zoom layer is switched off by the mode.
        el.querySelector('.turn-root')?.dispatchEvent(new PointerEvent('pointercancel', { pointerId: pid, pointerType: 'touch', bubbles: true }))
        flushSync(() => A.current.start())
        const r = document.createRange()
        r.setStart(hit.node, hit.start)
        r.setEnd(hit.node, hit.end)
        const sel = window.getSelection()
        sel?.removeAllRanges()
        sel?.addRange(r)
        fired = performance.now()
      }, HOLD_MS)
    }
    const onMove = (e: PointerEvent) => {
      if (e.pointerId !== id) return
      x = e.clientX
      y = e.clientY
      if (Math.hypot(x - x0, y - y0) > SLOP) clear()
    }
    const onEnd = (e: PointerEvent) => {
      if (e.pointerId === id) clear()
    }
    // The browser's own long-press menu (image or link actions) must not appear over a page.
    const onMenu = (e: Event) => {
      if (!A.current.active() && (e.target as HTMLElement).closest('.turn-root')) e.preventDefault()
    }
    const onSel = () => {
      if (!A.current.active() || performance.now() - fired < 400) return
      const s = window.getSelection()
      if (!s || s.isCollapsed) A.current.end()
    }

    el.addEventListener('pointerdown', onDown, true)
    el.addEventListener('pointermove', onMove, true)
    el.addEventListener('pointerup', onEnd, true)
    el.addEventListener('pointercancel', onEnd, true)
    el.addEventListener('contextmenu', onMenu)
    document.addEventListener('selectionchange', onSel)
    return () => {
      clear()
      el.removeEventListener('pointerdown', onDown, true)
      el.removeEventListener('pointermove', onMove, true)
      el.removeEventListener('pointerup', onEnd, true)
      el.removeEventListener('pointercancel', onEnd, true)
      el.removeEventListener('contextmenu', onMenu)
      document.removeEventListener('selectionchange', onSel)
    }
  }, [box, enabled])
}
