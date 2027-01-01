import { useTranslation } from 'react-i18next'
import { EyeIcon } from './icons'

/** The "hide read books" switch next to the shelf sort: an icon button in the frame of a .seg pill. */
export function HideReadToggle({ on, onChange }: { on: boolean; onChange: (on: boolean) => void }) {
  const { t } = useTranslation()
  return (
    <div className="seg lib-hide">
      <button type="button" aria-pressed={on} aria-label={t('library.hideRead.label')} title={on ? t('library.hideRead.showTitle') : t('library.hideRead.hideTitle')} onClick={() => onChange(!on)}>
        <EyeIcon off={on} />
      </button>
    </div>
  )
}

/** The note on a shelf where the filter hides everything. */
export function AllRead({ onShow }: { onShow: () => void }) {
  const { t } = useTranslation()
  return (
    <div className="muted lib-all-read">
      <span>{t('library.hideRead.allRead')}</span>
      <button type="button" className="btn" onClick={onShow}>
        {t('library.hideRead.show')}
      </button>
    </div>
  )
}
