// Draws the night light over the reader: a shade on the page (`.reader::after`, below the bars), a layer
// over everything (tint, and as much darkness as menus can take) and the indicator of the edge swipe.
import { useCallback, useEffect, useLayoutEffect, useState, useSyncExternalStore, type CSSProperties } from 'react'
import { setBarShade } from '../../themes'
import { IconMoon, IconSun } from '../icons'
import { flushNight, getPrefs, levels, MAX_DIM, nextBoundary, openNight, refreshNight, setNightPanel, tint, useNightFade, useNightOn, useNightPrefs } from './night'
import './night.css'
import { useEdgeSwipe } from './useEdgeSwipe'

/** The timer never sleeps longer: the clock of a device can jump, and timers stand still while it sleeps. */
const TICK_MS = 60_000
const PILL_MS = 700

function subscribeMode(fn: () => void) {
  const mo = new MutationObserver(fn)
  mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-mode'] })
  return () => mo.disconnect()
}
const isDarkMode = () => document.documentElement.dataset.mode === 'dark'

/** Follows the schedule while the reader is open. */
function useSchedule() {
  const prefs = useNightPrefs()
  useEffect(() => {
    let timer: number | undefined
    const tick = () => {
      window.clearTimeout(timer)
      refreshNight()
      const next = nextBoundary(getPrefs(), new Date())
      if (next !== null) timer = window.setTimeout(tick, Math.min(TICK_MS, next - Date.now()))
    }
    tick()
    document.addEventListener('visibilitychange', tick)
    return () => {
      window.clearTimeout(timer)
      document.removeEventListener('visibilitychange', tick)
    }
  }, [prefs])
}

export function NightLight() {
  const prefs = useNightPrefs()
  const on = useNightOn()
  const fade = useNightFade()
  const dark = useSyncExternalStore(subscribeMode, isDarkMode)
  const { k, ui, page, warm } = levels(prefs.dim, prefs.warm, on, dark)

  useLayoutEffect(() => {
    openNight()
    const root = document.documentElement
    window.addEventListener('pagehide', flushNight)
    return () => {
      window.removeEventListener('pagehide', flushNight)
      flushNight()
      setNightPanel(false)
      root.style.removeProperty('--night-page')
      root.style.removeProperty('--night-fade')
      setBarShade(1)
    }
  }, [])
  useSchedule()

  useLayoutEffect(() => {
    const { style } = document.documentElement
    style.setProperty('--night-fade', `${fade}ms`)
    style.setProperty('--night-page', String(1 - page))
  }, [page, fade])
  // The system bars go darker with the page; once per frame is enough.
  useEffect(() => {
    const frame = requestAnimationFrame(() => setBarShade(k))
    return () => cancelAnimationFrame(frame)
  }, [k])

  // The top layer stays until it has faded out.
  const [shown, setShown] = useState(on)
  if (on && !shown) setShown(true)
  useEffect(() => {
    if (on || !shown) return
    const timer = window.setTimeout(() => setShown(false), fade)
    return () => window.clearTimeout(timer)
  }, [on, shown, fade])

  const [pill, setPill] = useState<{ value: number; held: boolean } | null>(null)
  const onSwipe = useCallback((value: number | null) => setPill((p) => (value !== null ? { value, held: true } : p && { ...p, held: false })), [])
  useEdgeSwipe(onSwipe)
  useEffect(() => {
    if (!pill || pill.held) return
    // Fades out (CSS) after a moment, then goes away.
    const timer = window.setTimeout(() => setPill(null), PILL_MS + 300)
    return () => window.clearTimeout(timer)
  }, [pill])

  const tinted = prefs.warm > 0
  return (
    <>
      {pill && (
        <div className="night-pill" data-held={pill.held} aria-hidden="true">
          <IconSun />
          <span className="night-pill-track">
            <i style={{ height: `${(pill.value / MAX_DIM) * 100}%` }} />
          </span>
          <IconMoon />
          <span>{pill.value} %</span>
        </div>
      )}
      {shown && (
        <div
          className={tinted ? 'night-top tinted' : 'night-top'}
          aria-hidden="true"
          style={{ '--night-fade': `${fade}ms`, '--night-o': tinted ? 1 : 1 - ui, '--night-c': tinted ? tint(ui, warm) : '#000000' } as CSSProperties}
        />
      )}
    </>
  )
}
