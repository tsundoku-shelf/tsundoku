import deluge from './assets/clients/deluge.svg'
import nzbget from './assets/clients/nzbget.svg'
import qbittorrent from './assets/clients/qbittorrent.svg'
import sabnzbd from './assets/clients/sabnzbd.svg'
import transmission from './assets/clients/transmission.svg'
import type { ClientKind } from './api/requests'

/** The official logo of each download client (see assets/clients/NOTICE.md). */
export const CLIENT_LOGO: Record<ClientKind, string> = { qbittorrent, transmission, deluge, sabnzbd, nzbget }
