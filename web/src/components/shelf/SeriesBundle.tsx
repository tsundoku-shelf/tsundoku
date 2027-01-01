import { useEffect, useRef, useState, type CSSProperties } from 'react'
import { useTranslation } from 'react-i18next'
import type { Series } from '../../api/books'
import { useEvenSpines } from '../../auth'
import { Cover } from './Cover'
import { FAN_MAX, FAN_QUERY, SPINE_HEIGHTS, SPINE_PALETTE, spineCount, useMedia, type SpineFit } from './spines'
import { inkOn, isRtl, stateOf, validColor } from './traces'

/** Spine widths of a fitted bundle: the regular spines share what the end spine and the real (theme) gaps leave of the width, never wider than natural. */
function fitVars(f: SpineFit, more: boolean) {
  const reg = more ? f.shown - 1 : f.shown
  return {
    '--reg': reg,
    '--E': `${more ? f.end : 0}px`,
    '--sw': `min(${f.nat}px, calc((${f.w}px - var(--E) - (var(--n) - 1) * var(--spine-gap)) / var(--reg)))`,
  }
}

/** The books turn out in a straight row on the shelf board; the distance between two covers is --spread (set per bundle in place()). */
const FAN_MIN_SPREAD = 12
/** Free room kept between the fanned row and the neighbours that make way. */
const PAD = 10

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
  const narrow = !!spineFit && spineFit.sw < 16
  const fan = useMedia(FAN_QUERY) && shown <= FAN_MAX && !more
  const ref = useRef<HTMLButtonElement>(null)
  // Volumes being read carry a ribbon, like a single cover (see shelf.css, .v3-rb*). The "+N" spine stands for all it hides.
  const reading = (k: number) => stateOf(series.volume_progress?.[k] ?? 0) === 'started'
  const readingAt = series.volume_progress?.findIndex((p) => stateOf(p) === 'started') ?? -1
  const rtl = isRtl({ library_kind: series.library_kind ?? 'book' }, series)
  const label = t('library.openSeries', { title: series.title, count: series.book_count })
  /** Cover of volume k: only its own (never another volume's, the series cover is volume 1); "" shows the cover face of the volume. */
  const cover = (k: number) => series.volume_covers?.[k] || ''
  /** Mark of spine k: its own volume's cover; the series cover only for volume 1 (it is that cover); else none. */
  const markOf = (k: number) => series.volume_covers?.[k] || (k === 0 ? series.cover_url : '')
  // Manga and comic volumes are one uniform format: equal spine heights. Books keep the staggered ones,
  // unless the user wants them equal too.
  const even = useEvenSpines()
  const heightOf = (k: number) => (even || series.library_kind === 'manga' || series.library_kind === 'comic' ? 1 : SPINE_HEIGHTS[k % SPINE_HEIGHTS.length])
  const pair = (i: number) => `${(i % SPINE_PALETTE) + 1}`
  // With a series picture, one wide image runs over all spines (each shows its slice). Without one, every spine takes
  // the colour of its own cover, wears the title of its volume ("Vol. N" without one) and a small round mark cut from its own cover.
  const picture = (series.banner ?? 0) > 0 ? `/api/v1/series/${series.id}/banner?v=${series.banner}` : ''
  // Where the motif is: the slices are cut around it (see .spine-slice[data-focus] in shelf.css).
  const focus = picture && series.banner_focus && (series.banner_aspect ?? 0) > 0 ? series.banner_focus : null
  const sliceStyle = focus ? ({ '--fx': focus[0], '--fy': focus[1], '--ar': series.banner_aspect } as CSSProperties) : undefined
  const [failed, setFailed] = useState<ReadonlySet<number>>(new Set())

  // Side faces are shown (data-turn) while the group is out: from pointer enter until it is back (leave + 320ms).
  const timers = useRef<number[]>([])
  const turn = (on: boolean) => ref.current?.toggleAttribute('data-turn', on)
  const later = (ms: number, fn: () => void) => timers.current.push(window.setTimeout(fn, ms))
  const reset = () => {
    timers.current.forEach(clearTimeout)
    timers.current = []
  }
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
    unpush()
    // The fold-back is opening backwards and takes as long (see shelf.css); the faces stay until it has fully ended.
    later(370 + (shown - 1) * 18 + 40, () => turn(false))
  }

  /** Keeps the fan inside the visible part of the shelf: shifts it away from the row's edges. */
  const place = () => {
    const el = ref.current
    const scroller = el?.closest('.shelf-scroll')
    const hopper = el?.firstElementChild
    if (!el || !scroller || !hopper) return
    const box = hopper.getBoundingClientRect()
    const area = scroller.getBoundingClientRect()
    const depth = (box.height * 2) / 3
    const half = (shown - 1) / 2
    // Covers side by side with a small gap; a row wider than the shelf overlaps itself (later covers on top) instead of lying over the neighbours.
    const room = area.width - 12
    const spread = shown > 1 ? Math.max(FAN_MIN_SPREAD, Math.min(depth + 6, (room - depth * 1.06) / (shown - 1))) : 0
    el.style.setProperty('--spread', `${spread}px`)
    const reach = half * spread + (depth / 2) * 1.06
    const centre = box.left + box.width / 2
    const left = area.left + 6 - (centre - reach)
    const right = area.right - 6 - (centre + reach)
    const fx = left > 0 ? left : right < 0 ? right : 0
    el.style.setProperty('--fx', `${fx}px`)
    // The fan's extent beyond the resting box (plus a margin): the neighbours on the shelf make room for it.
    const fanL = centre + fx - reach - PAD
    const fanR = centre + fx + reach + PAD
    push(Math.max(0, box.left - fanL), Math.max(0, fanR - box.right))
  }

  /** Neighbours on the same shelf (items and their tags) slide aside by --push (see shelf.css); no React state, only custom properties. */
  const pushed = useRef<HTMLElement[]>([])
  const unpush = () => {
    pushed.current.forEach((n) => n.style.removeProperty('--push'))
    pushed.current = []
    ref.current?.closest('.shelf-inner')?.removeAttribute('data-fanned')
  }
  useEffect(() => () => { reset(); unpush() }, []) // eslint-disable-line react-hooks/exhaustive-deps
  const push = (l: number, r: number) => {
    unpush()
    const item = ref.current?.closest('.shelf-item')
    const inner = item?.closest('.shelf-inner')
    if (!item || !inner) return
    const at = Array.prototype.indexOf.call(item.parentElement?.children ?? [], item)
    for (const row of [item.parentElement, inner.querySelector('.shelf-tags')]) {
      Array.from(row?.children ?? []).forEach((c, i) => {
        if (i === at) return
        ;(c as HTMLElement).style.setProperty('--push', `${i < at ? -l : r}px`)
        pushed.current.push(c as HTMLElement)
      })
    }
    ;(inner as HTMLElement).style.setProperty('--fold', `${(shown - 1) * 18}ms`)
    inner.setAttribute('data-fanned', '')
  }

  return (
    <button
      ref={ref}
      type="button"
      className="bundle"
      style={{ '--n': shown, ...(spineFit ? fitVars(spineFit, more) : null) } as CSSProperties}
      data-narrow={narrow ? '' : undefined}
      data-tiny={spineFit && spineFit.sw < 6 * `${series.book_count}`.length + 4 ? '' : undefined}
      data-pic={picture ? '' : undefined}
      onClick={onOpen}
      onPointerEnter={fan ? enter : undefined}
      onPointerLeave={fan ? leave : undefined}
      aria-label={readingAt < 0 ? label : t('library.openSeriesReading', { label, n: readingAt + 1 })}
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
            const ribbon = reading(k) || (last && !!series.volume_progress?.slice(k).some((p) => stateOf(p) === 'started'))
            const color = validColor(series.volume_colors?.[k])
            const spineStyle = color ? ({ '--c': color, '--cf': inkOn(color) } as CSSProperties) : undefined
            return (
              <span key={k} className={last ? 'v3 v3-more' : 'v3'} style={style}>
                {fan && armed && (
                  <>
                    <span className="v3-bk" />
                    <span className="v3-tp" />
                    <span className="v3-cv">
                      <Cover src={cover(k)} title={series.volume_titles?.[k] || series.title} badge={`${k + 1}`} />
                    </span>
                    {ribbon && (
                      <span className={rtl ? 'v3-rb v3-rb-rtl' : 'v3-rb'}>
                        <span className="v3-rb-top" />
                        <span className="v3-rb-tail" />
                      </span>
                    )}
                  </>
                )}
                {picture ? (
                  <span className="spine spine-pic">
                    <img className="spine-slice" data-focus={focus ? '' : undefined} style={sliceStyle} src={picture} alt="" loading="lazy" decoding="async" draggable={false} />
                    <span className={last ? 'spine-chip spine-no-more' : 'spine-chip'}>{n}</span>
                  </span>
                ) : (
                  <span className="spine spine-col" style={spineStyle}>
                    <span className="spine-tint" aria-hidden="true">
                      {!last && !narrow && markOf(k) && !failed.has(k) && (
                        <span className="spine-mark">
                          <img src={markOf(k)} alt="" loading="lazy" decoding="async" draggable={false} onError={() => setFailed((s) => new Set(s).add(k))} />
                        </span>
                      )}
                    </span>
                    <span className="spine-title">{series.volume_titles?.[k] || t('library.spineVolume', { n: k + 1 })}</span>
                    <span className={last ? 'spine-no spine-no-more' : 'spine-no'}>{n}</span>
                  </span>
                )}
                {ribbon && (
                  <>
                    <span className="v3-mark v3-mark-top" />
                    <span className="v3-mark v3-mark-tail" />
                  </>
                )}
              </span>
            )
          })}
        </span>
      </span>
    </button>
  )
}
