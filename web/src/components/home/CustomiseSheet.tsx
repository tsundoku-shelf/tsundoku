import { useTranslation } from 'react-i18next'
import { Sheet } from '../Sheet'
import type { HomeSection } from './logic'

/** One switch per section of the home page; every change is saved at once. */
export function CustomiseSheet({ open, sections, hidden, failed, onChange, onClose }: { open: boolean; sections: readonly HomeSection[]; hidden: string[]; failed: boolean; onChange: (id: HomeSection, shown: boolean) => void; onClose: () => void }) {
  const { t } = useTranslation()
  return (
    <Sheet open={open} title={t('home.customise.title')} onClose={onClose}>
      <ul className="home-opts">
        {sections.map((id) => (
          <li key={id} className="home-opt">
            <span className="row-text">
              <span className="row-title" id={`home-opt-${id}`}>
                {t(`home.customise.sections.${id}.name`)}
              </span>
              <span className="row-hint" id={`home-opt-${id}-hint`}>
                {t(`home.customise.sections.${id}.hint`)}
              </span>
            </span>
            <button
              type="button"
              className="switch"
              role="switch"
              aria-checked={!hidden.includes(id)}
              aria-labelledby={`home-opt-${id}`}
              aria-describedby={`home-opt-${id}-hint`}
              onClick={() => onChange(id, hidden.includes(id))}
            />
          </li>
        ))}
      </ul>
      {failed && (
        <p className="error small" role="alert">
          {t('home.customise.failed')}
        </p>
      )}
    </Sheet>
  )
}
