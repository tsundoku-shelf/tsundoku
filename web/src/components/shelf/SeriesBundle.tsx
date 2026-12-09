import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import type { Series } from '../../api'
import { Cover } from './Cover'
import { COMPACT_QUERY, FAN_MAX, FAN_QUERY, SPINE_HEIGHTS, SPINE_PALETTE, spineCount, useMedia, type SpineFit } from './spines'
import { inkOn, validColor } from './traces'

/** Spine widths of a fitted bundle: the regular spines share what the end spine and the real (theme) gaps leave of the width, never wider than natural. */
function fitVars(f: SpineFit, more: boolean) {
  const reg = more ? f.shown - 1 : f.shown
  return {
    '--reg': reg,
    '--E': `${more ? f.end : 0}px`,
    '--sw': `min(${f.nat}px, calc((${f.w}px - var(--E) - (var(--n) - 1) * var(--spine-gap)) / var(--reg)))`,
  }
}

/** Fan geometry per cover step (keep in sync with --spread and --step in shelf.css). */
const FAN = { wide: { spread: 30, step: 9 }, compact: { spread: 12, step: 5 } }

/**
 * A series as a group of real 3D books, one per volume (narrower spines when the row is tight; if even the narrowest do not
 * fit, the last spine reads "+N"). At rest only the spines show,
 * standing straight on the shelf. On hover (pointers only) the group turns so the covers
 * face front; the covers fan out while it turns (see shelf.css). All motion lives in shelf.css.
 */
export function SeriesBundle({ series, fit: spineFit, onOpen }: { series: Series; fit?: SpineFit; onOpen: () => void }) {
  const { t } = useTranslation()
  const shown = spineFit?.shown ?? spineCount(series)
  // Long series do not fan out (hundreds of 3D layers and covers); they only lift.
  const more = series.book_count > shown
  const fan = useMedia(FAN_QUERY) && shown <= FAN_MAX && !more
  const ref = useRef<HTMLButtonElement>(null)
  /** Cover of volume k: its own, or the series cover where the volume has none. */
  const cover = (k: number) => series.volume_covers?.[k] || series.cover_url
  // Manga and comic volumes are one uniform format: equal spine heights. Books keep the staggered ones.
  const heightOf = (k: number) => (series.library_kind === 'manga' || series.library_kind === 'comic' ? 1 : SPINE_HEIGHTS[k % SPINE_HEIGHTS.length])
  const pair = (i: number) => `${(i % SPINE_PALETTE) + 1}`
  // With a series picture, one wide image runs over all spines (each shows its slice). Without one, every spine takes
  // the colour of its own cover, wears the title of its volume ("Vol. N" without one) and a small round mark cut from the first cover.
  const picture = (series.banner ?? 0) > 0 ? `/api/v1/series/${series.id}/banner?v=${series.banner}` : ''
  const mark = cover(0)
  const [markFailed, setMarkFailed] = useState(false)

  // Side faces are shown (data-turn) while the group is out: from pointer enter until it is back (leave + 320ms).
  const timers = useRef<number[]>([])
  const turn = (on: boolean) => ref.current?.toggleAttribute('data-turn', on)
  const later = (ms: number, fn: () => void) => timers.current.push(window.setTimeout(fn, ms))
  const reset = () => {
    timers.current.forEach(clearTimeout)
    timers.current = []
  }
  useEffect(() => reset, [])
  // A bundle is flat spines until the pointer first comes: then it gets its 3D structure (data-armed), the faces of
  // the fan with their cover images, and a frame later the transitions (data-ready, see shelf.css). A library of
  // thousands of series would otherwise carry thousands of 3D layers and six more covers per bundle, unseen.
  const [armed, setArmed] = useState(false)
  const enter = () => {
    reset()
    place()
    const el = ref.current
    if (!el) return
    if (el.hasAttribute('data-ready')) return turn(true)
    el.toggleAttribute('data-armed', true)
    setArmed(true)
    later(32, () => {
      el.toggleAttribute('data-ready', true)
      turn(true)
    })
  }
  const leave = () => {
    reset()
    later(320, () => turn(false))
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
      style={{ '--n': shown, ...(spineFit ? fitVars(spineFit, more) : null) } as CSSProperties}
      data-narrow={spineFit && spineFit.sw < 16 ? '' : undefined}
      data-tiny={spineFit && spineFit.sw < 6 * `${series.book_count}`.length + 4 ? '' : undefined}
      data-pic={picture ? '' : undefined}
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
              '--off': k - (shown - 1) / 2,
              '--hr': heightOf(k),
              '--h': `calc(var(--shelf-h) * ${heightOf(k)})`,
              '--a-bg': `var(--spine-${pair(series.id)}-bg)`,
              '--a-fg': `var(--spine-${pair(series.id)}-fg)`,
              '--b-bg': `var(--spine-${pair(series.id + 1)}-bg)`,
              '--b-fg': `var(--spine-${pair(series.id + 1)}-fg)`,
            } as CSSProperties
            const color = validColor(series.volume_colors?.[k])
            const spineStyle = color ? ({ '--c': color, '--cf': inkOn(color) } as CSSProperties) : undefined
            return (
              <span key={k} className={last ? 'v3 v3-more' : 'v3'} style={style}>
                {fan && armed && (
                  <>
                    <span className="v3-bk" />
                    <span className="v3-tp" />
                    <span className="v3-cv">
                      <Cover src={cover(k)} title={series.title} badge={`${k + 1}`} />
                    </span>
                  </>
                )}
                {picture ? (
                  <span className="spine spine-pic">
                    <img className="spine-slice" src={picture} alt="" loading="lazy" decoding="async" draggable={false} />
                    <span className={last ? 'spine-chip spine-no-more' : 'spine-chip'}>{n}</span>
                  </span>
                ) : (
                  <span className="spine spine-col" style={spineStyle}>
                    <span className="spine-tint" aria-hidden="true">
                      {mark && !markFailed && (
                        <span className="spine-mark">
                          <img src={mark} alt="" loading="lazy" decoding="async" draggable={false} onError={() => setMarkFailed(true)} />
                        </span>
                      )}
                    </span>
                    <span className="spine-title">{series.volume_titles?.[k] || t('library.spineVolume', { n: k + 1 })}</span>
                    <span className={last ? 'spine-no spine-no-more' : 'spine-no'}>{n}</span>
                  </span>
                )}
              </span>
            )
          })}
        </span>
      </span>
    </button>
  )
}
