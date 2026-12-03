import { useEffect, useRef, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import type { Series } from '../../api'
import { Cover } from './Cover'
import { COMPACT_QUERY, FAN_QUERY, SPINE_HEIGHTS, SPINE_PALETTE, spineCount, useMedia } from './spines'

/** Fan geometry per cover step (keep in sync with --spread and --step in shelf.css). */
const FAN = { wide: { spread: 30, step: 9 }, compact: { spread: 12, step: 5 } }

/**
 * A series as a group of real 3D books, one per volume (at most six). At rest only the spines show,
 * standing straight on the shelf. On hover (pointers only) the group turns so the covers
 * face front, then the covers fan out. All motion lives in shelf.css.
 */
export function SeriesBundle({ series, onOpen }: { series: Series; onOpen: () => void }) {
  const { t } = useTranslation()
  const fan = useMedia(FAN_QUERY)
  const ref = useRef<HTMLButtonElement>(null)
  const shown = spineCount(series)
  const more = series.book_count > shown
  /** Cover of volume k: its own, or the series cover where the volume has none. */
  const cover = (k: number) => series.volume_covers?.[k] || series.cover_url
  const pair = (i: number) => `${(i % SPINE_PALETTE) + 1}`

  // Side faces are shown (data-turn) while the group turns: on the way in and, after the fan collapsed, on the way back.
  const timers = useRef<number[]>([])
  const turn = (on: boolean) => ref.current?.toggleAttribute('data-turn', on)
  const later = (ms: number, fn: () => void) => timers.current.push(window.setTimeout(fn, ms))
  const reset = () => {
    timers.current.forEach(clearTimeout)
    timers.current = []
  }
  useEffect(() => reset, [])
  const enter = () => {
    reset()
    place()
    turn(true)
    later(240, () => turn(false))
  }
  const leave = () => {
    reset()
    later(160, () => turn(true))
    later(400, () => turn(false))
  }

  /** Keeps the fan inside the visible part of the shelf: shifts it away from the row's edges. */
  const place = () => {
    const el = ref.current
    const scroller = el?.closest('.shelf-scroll')
    const hopper = el?.firstElementChild
    if (!el || !scroller || !hopper) return
    const g = window.matchMedia(COMPACT_QUERY).matches ? FAN.compact : FAN.wide
    const box = hopper.getBoundingClientRect()
    const area = scroller.getBoundingClientRect()
    const depth = (box.height * 2) / 3
    const half = (shown - 1) / 2
    const reach = half * g.spread + (depth / 2) * Math.cos((half * g.step * Math.PI) / 180) + box.height * Math.sin((half * g.step * Math.PI) / 180)
    const centre = box.left + box.width / 2
    const left = area.left + 6 - (centre - reach)
    const right = area.right - 6 - (centre + reach)
    el.style.setProperty('--fx', `${left > 0 ? left : right < 0 ? right : 0}px`)
  }

  return (
    <button
      ref={ref}
      type="button"
      className="bundle"
      style={{ '--n': shown } as CSSProperties}
      onClick={onOpen}
      onPointerEnter={fan ? enter : undefined}
      onPointerLeave={fan ? leave : undefined}
      aria-label={t('library.openSeries', { title: series.title, count: series.book_count })}
    >
      <span className="bundle-hopper" aria-hidden="true">
        <span className="b3">
          {Array.from({ length: shown }, (_, k) => {
            const last = k === shown - 1 && more
            const n = last ? `+${series.book_count - shown + 1}` : `${k + 1}`
            const style = {
              '--i': k,
              '--h': `calc(var(--shelf-h) * ${SPINE_HEIGHTS[k]})`,
              '--a-bg': `var(--spine-${pair(series.id)}-bg)`,
              '--a-fg': `var(--spine-${pair(series.id)}-fg)`,
              '--b-bg': `var(--spine-${pair(series.id + 1)}-bg)`,
              '--b-fg': `var(--spine-${pair(series.id + 1)}-fg)`,
            } as CSSProperties
            return (
              <span key={k} className="v3" style={style}>
                {fan && (
                  <>
                    <span className="v3-bk" />
                    <span className="v3-tp" />
                    <span className="v3-cv">
                      <Cover src={cover(k)} title={series.title} badge={`${k + 1}`} />
                    </span>
                  </>
                )}
                <span className="spine">
                  <span className="spine-title">{series.title}</span>
                  <span className="spine-no">{n}</span>
                </span>
              </span>
            )
          })}
        </span>
        {fan && (
          <span className="fan">
            {Array.from({ length: shown }, (_, k) => (
              <span key={k} className="fan-c" style={{ '--i': k, '--off': k - (shown - 1) / 2, zIndex: k + 1 } as CSSProperties}>
                <Cover src={cover(k)} title={series.title} badge={`${k + 1}`} />
              </span>
            ))}
          </span>
        )}
      </span>
    </button>
  )
}
