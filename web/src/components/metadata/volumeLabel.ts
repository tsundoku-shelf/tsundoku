import type { TFunction } from 'i18next'
import type { SeriesBanner } from '../../api/metadata'

/** "Vol. 3" or the title of a volume without a number. */
export function volumeLabel(v: SeriesBanner['volumes'][number], t: TFunction) {
  return v.number !== null ? t('metadata.edit.banner.volume', { number: Number.isInteger(v.number) ? v.number : Math.round(v.number * 10) / 10 }) : v.title
}
