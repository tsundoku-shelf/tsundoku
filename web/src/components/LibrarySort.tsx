import { useTranslation } from 'react-i18next'
import { Select } from './Select'
import { SORT_FIELDS, defaultOrder, type LibraryOrder, type LibrarySortField } from './useLibrarySort'

/** Compact sort control for the page head: one segmented pill: the field (opens the custom menu) and a button that flips the direction. */
export function LibrarySort({ sort, order, onChange, fields = SORT_FIELDS }: { sort: LibrarySortField; order: LibraryOrder; onChange: (sort: LibrarySortField, order: LibraryOrder) => void; /** The fields to offer. */ fields?: readonly LibrarySortField[] }) {
  const { t } = useTranslation()
  const desc = order === 'desc'
  const title = desc ? t('library.sort.descTitle') : t('library.sort.ascTitle')
  return (
    <div className="seg lib-sort" role="group" aria-label={t('library.sort.label')}>
      <Select
        size="compact"
        className="lib-sort-select"
        value={sort}
        onChange={(v) => onChange(v as LibrarySortField, defaultOrder(v as LibrarySortField))}
        options={fields.map((f) => ({ value: f, label: t(`library.sort.${f}`) }))}
        aria-label={t('library.sort.label')}
      />
      <button type="button" className={desc ? 'lib-sort-dir desc' : 'lib-sort-dir'} aria-label={title} title={title} onClick={() => onChange(sort, desc ? 'asc' : 'desc')}>
        <svg className="lib-sort-arrow" width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
          <path d="M12 19V5M5.5 11.5L12 5l6.5 6.5" />
        </svg>
      </button>
    </div>
  )
}
