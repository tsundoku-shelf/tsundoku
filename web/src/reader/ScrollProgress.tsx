import { useEffect, useLayoutEffect, useMemo, useRef } from 'react'
import { useTranslation } from 'react-i18next'

type Props = {
  /** Position when rendered, 0..1. */
  fraction: number
  /** Positions while scrolling; they are written to the DOM, so that nothing re-renders per scroll event. */
  watch: (cb: (fraction: number) => void) => () => void
  /** Shown instead of the percentage. */
  text?: string
  rtl?: boolean
  onTap: () => void
}

/** The strip under a scrolled column: a slim bar that fills while reading, with its label. */
export function ScrollProgress({ fraction, watch, text, rtl, onTap }: Props) {
  const { t, i18n } = useTranslation()
  const pct = useMemo(() => new Intl.NumberFormat(i18n.language, { style: 'percent' }), [i18n.language])
  const root = useRef<HTMLDivElement>(null)
  const fill = useRef<HTMLSpanElement>(null)
  const label = useRef<HTMLSpanElement>(null)
  const value = useRef(fraction)
  const draw = useRef(() => {})
  useLayoutEffect(() => {
    value.current = fraction
  }, [fraction])
  useLayoutEffect(() => {
    draw.current = () => {
      const f = value.current
      const shown = text ?? pct.format(f)
      fill.current!.style.transform = `scaleX(${f})`
      label.current!.textContent = shown
      root.current!.setAttribute('aria-valuenow', String(Math.round(f * 100)))
      root.current!.setAttribute('aria-valuetext', shown)
    }
    draw.current()
  })
  useEffect(() => {
    let frame = 0
    const off = watch((f) => {
      value.current = f
      frame ||= requestAnimationFrame(() => {
        frame = 0
        draw.current()
      })
    })
    return () => {
      off()
      cancelAnimationFrame(frame)
    }
  }, [watch])
  return (
    <div ref={root} className="rd-sp" role="progressbar" aria-label={t('reader.position')} aria-valuemin={0} aria-valuemax={100} data-rtl={rtl} data-time={text !== undefined} onClick={onTap}>
      <span className="rd-sp-track">
        <span ref={fill} className="rd-sp-fill" />
      </span>
      <span ref={label} className="rd-sp-text" />
    </div>
  )
}
