import { useTranslation } from 'react-i18next'

/** Error text of a failed download. */
export function useFailureText() {
  const { t } = useTranslation()
  return (reason: string | undefined) => t(`offline.failed.${reason === 'quota' || reason === 'network' || reason === 'unsupported' ? reason : 'failed'}`)
}
