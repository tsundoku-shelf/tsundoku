import { useTranslation } from 'react-i18next'
import { CLIENT_LOGO } from '../clientLogos'
import { protocolOf, type ClientKind } from '../api/requests'

/** The official logo of a download client in a small tile. */
export function ClientLogo({ kind }: { kind: ClientKind }) {
  const { t } = useTranslation()
  return (
    <span className={`kind-tile logo ${protocolOf(kind)}`}>
      <img src={CLIENT_LOGO[kind]} alt={t(`requests.kind.${kind}`)} width="26" height="26" />
    </span>
  )
}
