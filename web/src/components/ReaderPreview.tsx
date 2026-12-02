import { useState } from 'react'
import { useTranslation } from 'react-i18next'

const SIZES = [15, 17, 19, 22]
const PAGES = ['light', 'sepia', 'dark'] as const

/** A static mock of the reader. The controls only change this preview, nothing is saved. */
export function ReaderPreview() {
  const { t } = useTranslation()
  const [size, setSize] = useState(1)
  const [tone, setTone] = useState<(typeof PAGES)[number]>('light')
  return (
    <div className="reader" data-tone={tone}>
      <span className="reader-chapter">{t('reader.chapter')}</span>
      <p style={{ fontSize: SIZES[size] }}>{t('reader.text1')}</p>
      <p style={{ fontSize: SIZES[size] }}>{t('reader.text2')}</p>
      <div className="reader-tools">
        <button type="button" className="tool-text" style={{ fontSize: 14 }} aria-label={t('reader.smaller')} disabled={size === 0} onClick={() => setSize(size - 1)}>
          A
        </button>
        <button type="button" className="tool-text" style={{ fontSize: 20 }} aria-label={t('reader.larger')} disabled={size === SIZES.length - 1} onClick={() => setSize(size + 1)}>
          A
        </button>
        <span className="tool-line" aria-hidden="true" />
        {PAGES.map((p) => (
          <button key={p} type="button" className={`tone tone-${p}`} aria-label={t(`reader.${p}`)} aria-pressed={tone === p} onClick={() => setTone(p)} />
        ))}
      </div>
      <span className="reader-foot">{t('reader.progress')}</span>
    </div>
  )
}
