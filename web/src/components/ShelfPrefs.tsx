import { useTranslation } from 'react-i18next'
import type { User } from '../api/account'
import { useSetEvenSpines } from '../auth'

/** How the shelves look, saved on the account. */
export function ShelfPrefs({ user }: { user: User }) {
  const { t } = useTranslation()
  const set = useSetEvenSpines()
  return (
    <section className="ac-card" aria-labelledby="h-shelf">
      <div className="ac-card-head">
        <h2 id="h-shelf">{t('account.shelf')}</h2>
        <p>{t('account.shelfHint')}</p>
      </div>
      <div className="ac-row ac-row-switch">
        <div className="ac-row-text">
          <span className="ac-row-title" id="shelf-even">{t('account.evenSpines')}</span>
          <span className="ac-row-hint" id="shelf-even-hint">{t('account.evenSpinesHint')}</span>
        </div>
        <button
          type="button"
          className="switch"
          role="switch"
          aria-checked={user.even_spines}
          aria-labelledby="shelf-even"
          aria-describedby="shelf-even-hint"
          onClick={() => set.mutate(!user.even_spines)}
        />
      </div>
      {set.isError && (
        <p className="error" role="alert">
          {t('errors.network')}
        </p>
      )}
    </section>
  )
}
