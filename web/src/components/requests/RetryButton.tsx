import { useTranslation } from 'react-i18next'

export function RetryButton({ onClick }: { onClick: () => void }) {
  const { t } = useTranslation()
  return (
    <button type="button" className="btn" onClick={onClick}>
      {t('loadError.retry')}
    </button>
  )
}
