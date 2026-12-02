import { useTranslation } from 'react-i18next'
import type { EngineProps } from './types'
import type { AnySettings } from './settings'

/** Stand-in for the engines that come in later stages (EPUB, PDF). */
export default function ComingSoon({ book, onExit }: Pick<EngineProps<AnySettings>, 'book' | 'onExit'>) {
  const { t } = useTranslation()
  return (
    <div className="rd-status">
      <h1>{book.title}</h1>
      <p>{t('reader.comingSoon', { format: book.format.toUpperCase() })}</p>
      <div className="rd-status-actions">
        <a className="button" href={`/api/v1/books/${book.id}/file`} download>
          {t('reader.download')}
        </a>
        <button onClick={onExit}>{t('reader.back')}</button>
      </div>
    </div>
  )
}
