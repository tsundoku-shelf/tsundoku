import { useTranslation } from 'react-i18next'
import type { MarksApi } from './useMarks'

export type PanelTab = { id: string; label: string; count?: number }

/** The tabs of the two lists, with how many marks there are. */
export function useMarkTabs(marks: MarksApi): PanelTab[] {
  const { t } = useTranslation()
  return [
    { id: 'bookmarks', label: t('reader.book.toc.bookmarks'), count: marks.bookmarks.length },
    { id: 'notes', label: t('reader.book.toc.notes'), count: marks.notes.length },
  ]
}
