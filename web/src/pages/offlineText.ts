// Sizes and texts shared by the "On this device" page and its settings.
import { useTranslation } from 'react-i18next'
import { formatSize } from '../api/requests'
import type { Follow, OfflineBook } from '../offline/idb'

export const bytesOf = (books: OfflineBook[]) => books.reduce((n, b) => n + b.bytes + (b.narration?.bytes ?? 0), 0)

export type Estimate = { usage: number; quota: number }

/** Why new volumes of the series are waiting. */
export function useHoldText() {
  const { t } = useTranslation()
  return (hold: NonNullable<Follow['hold']>) => t(`offline.follow.${hold.reason}`, { count: hold.count })
}

export function useStorageText(estimate: Estimate | null, total: number) {
  const { t, i18n } = useTranslation()
  const size = (n: number) => formatSize(n, i18n.language)
  return estimate ? t('offline.storage.free', { used: size(estimate.usage), free: size(Math.max(0, estimate.quota - estimate.usage)) }) : t('offline.storage.books', { size: size(total) })
}
