// The controls of reading aloud: a compact bar over the foot of the page.
import { useLayoutEffect, type MouseEvent, type RefObject } from 'react'
import { useTranslation } from 'react-i18next'
import { IconClose, IconPause, IconPlay, IconSkip } from '../../icons'
import { RATES } from './prefs'
import type { Speech } from './useSpeech'

/** As in MarkButtons: after a click (not a key) the focus is given back, so that the reader's keys work. */
const run = (fn: () => void) => (e: MouseEvent<HTMLButtonElement>) => {
  if (e.detail > 0) e.currentTarget.blur()
  fn()
}

export function SpeechBar({ speech, chrome, ref }: { speech: Speech; chrome: boolean; ref: RefObject<HTMLDivElement | null> }) {
  const { t, i18n } = useTranslation()
  const number = new Intl.NumberFormat(i18n.language, { minimumFractionDigits: 1, maximumFractionDigits: 1 })
  const playing = speech.state === 'playing'

  // While the reader's bars are shown, the controls stand above the bottom one.
  useLayoutEffect(() => {
    const el = ref.current
    const footer = el?.parentElement?.querySelector<HTMLElement>('.rd-bottom')
    if (!el || !footer || !chrome) return
    const lift = () => el.style.setProperty('--bk-lift', `${footer.offsetHeight + 12}px`)
    lift()
    const watch = new ResizeObserver(lift)
    watch.observe(footer)
    return () => {
      watch.disconnect()
      el.style.removeProperty('--bk-lift')
    }
  }, [chrome, ref, speech.open])

  if (!speech.open) return null
  return (
    <div ref={ref} className="bk-speech" data-chrome={chrome} role="region" aria-label={t('reader.book.speech.title')}>
      {speech.error && (
        <div className="bk-speech-error" role="alert">
          <span>{t(speech.error === 'noVoice' ? 'reader.book.speech.noVoice' : 'reader.book.speech.stopped')}</span>
          <button type="button" className="btn sm" onClick={run(speech.retry)}>{t('actions.retry')}</button>
        </div>
      )}
      <div className="bk-speech-row">
        <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.speech.previous')} title={t('reader.book.speech.previous')} onClick={run(() => speech.skip(-1))}>
          <IconSkip />
        </button>
        <button type="button" className="btn icon rd-ib" aria-label={t(playing ? 'reader.book.speech.pause' : 'reader.book.speech.play')} title={t(playing ? 'reader.book.speech.pause' : 'reader.book.speech.play')} onClick={run(speech.toggle)}>
          {playing ? <IconPause /> : <IconPlay />}
        </button>
        <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.speech.next')} title={t('reader.book.speech.next')} onClick={run(() => speech.skip(1))}>
          <IconSkip style={{ rotate: '180deg' }} />
        </button>
        <select className="bk-speech-rate" aria-label={t('reader.book.speech.rate')} value={speech.rate} onChange={(e) => speech.setRate(Number(e.target.value))}>
          {RATES.map((r) => (
            <option key={r} value={r}>{`${number.format(r)}×`}</option>
          ))}
        </select>
        <select className="bk-speech-voice" aria-label={t('reader.book.speech.voice')} value={speech.voice} onChange={(e) => speech.setVoice(e.target.value)}>
          {speech.voices.length === 0 && <option value="">{t('reader.book.speech.deviceVoice')}</option>}
          {speech.voices.map((v) => (
            // In front: a narrow bar cuts the end of the name off.
            <option key={v.id} value={v.id}>{v.local ? v.name : t('reader.book.speech.online', { name: v.name })}</option>
          ))}
        </select>
        <button type="button" className="btn icon rd-ib" aria-label={t('reader.book.speech.close')} title={t('reader.book.speech.close')} onClick={speech.close}>
          <IconClose />
        </button>
      </div>
    </div>
  )
}
