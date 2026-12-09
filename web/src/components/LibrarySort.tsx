import { useTranslation } from 'react-i18next'
import { Select } from './Select'
import { SORT_FIELDS, defaultOrder, type LibraryOrder, type LibrarySortField } from './useLibrarySort'

/** Compact sort control for the page head: the field in the custom select, and a button that flips the direction. */
export function LibrarySort({ sort, order, onChange }: { sort: LibrarySortField; order: LibraryOrder; onChange: (sort: LibrarySortField, order: LibraryOrder) => void }) {
  const { t } = useTranslation()
  const desc = order === 'desc'
  const title = desc ? t('library.sort.descTitle') : t('library.sort.ascTitle')
  return (
    <div className="lib-sort" role="group" aria-label={t('library.sort.label')}>
      <Select
        size="form"
        className="lib-sort-select"
        value={sort}
        onChange={(v) => onChange(v as LibrarySortField, defaultOrder(v as LibrarySortField))}
        options={SORT_FIELDS.map((f) => ({ value: f, label: t(`library.sort.${f}`) }))}
        aria-label={t('library.sort.label')}
      />
      <button type="button" className="btn icon lib-sort-dir" aria-label={t('library.sort.reverse')} title={title} aria-pressed={desc} onClick={() => onChange(sort, desc ? 'asc' : 'desc')}>
        <svg className="lib-sort-arrow" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M12 19V5M5.5 11.5L12 5l6.5 6.5" />
        </svg>
      </button>
    </div>
  )
}
