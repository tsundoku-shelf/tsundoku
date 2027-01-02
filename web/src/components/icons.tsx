import type { ReactNode } from 'react'

function Icon({ children, size = 20 }: { children: ReactNode; size?: number }) {
  return (
    <svg width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  )
}

export const LockIcon = ({ open = false }: { open?: boolean }) => (
  <Icon size={18}>
    <rect x="5" y="11" width="14" height="9" rx="1.5" />
    <path d={open ? 'M8 11V8a4 4 0 0 1 7.5-2' : 'M8 11V8a4 4 0 0 1 8 0v3'} />
  </Icon>
)
export const EyeIcon = ({ off = false }: { off?: boolean }) => (
  <Icon size={18}>
    <path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" />
    <circle cx="12" cy="12" r="3" />
    {off && <path d="M4 4l16 16" />}
  </Icon>
)
/** Books standing on a board. */
export const BoardIcon = ({ size = 16 }: { size?: number }) => (
  <Icon size={size}>
    <path d="M3 20h18M6 16V6h3v10M11 16V4h3v12M16 16V7h3v9" />
  </Icon>
)
export const ChevronIcon = ({ up = false, size = 16 }: { up?: boolean; size?: number }) => (
  <Icon size={size}>
    <path d={up ? 'M6 15l6-6 6 6' : 'M6 9l6 6 6-6'} />
  </Icon>
)
/** Six dots: a handle to drag by. */
export const GripIcon = ({ size = 16 }: { size?: number }) => (
  <Icon size={size}>
    <path d="M9 6h.01M15 6h.01M9 12h.01M15 12h.01M9 18h.01M15 18h.01" strokeWidth="3.4" />
  </Icon>
)
export const ResetIcon = () => (
  <Icon size={18}>
    <path d="M3 12a9 9 0 1 0 3-6.7" />
    <path d="M3 4v5h5" />
  </Icon>
)
export const RefreshIcon = () => (
  <Icon size={18}>
    <path d="M20 11a8 8 0 0 0-14-4.5L4 9" />
    <path d="M4 4v5h5" />
    <path d="M4 13a8 8 0 0 0 14 4.5L20 15" />
    <path d="M20 20v-5h-5" />
  </Icon>
)
export const PencilIcon = () => (
  <Icon size={16}>
    <path d="M4 20h4L19 9l-4-4L4 16v4z" />
    <path d="M13.5 6.5l4 4" />
  </Icon>
)
export const CheckIcon = () => (
  <Icon size={16}>
    <circle cx="12" cy="12" r="9" />
    <path d="M7.5 12.5l3 3 6-6.5" />
  </Icon>
)
/** The empty counterpart of CheckIcon: not read. */
export const CircleIcon = () => (
  <Icon size={16}>
    <circle cx="12" cy="12" r="9" />
  </Icon>
)
export const CloseIcon = () => (
  <Icon>
    <path d="M6 6l12 12M18 6L6 18" />
  </Icon>
)
export const InfoIcon = ({ size = 16 }: { size?: number }) => (
  <Icon size={size}>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 11v5M12 7.6v.1" />
  </Icon>
)
export const SlidersIcon = () => (
  <Icon size={16}>
    <path d="M4 7h9M19 7h1M4 17h1M11 17h9" />
    <circle cx="16" cy="7" r="2.5" />
    <circle cx="8" cy="17" r="2.5" />
  </Icon>
)
export const SearchIcon = () => (
  <Icon size={18}>
    <circle cx="11" cy="11" r="6.5" />
    <path d="M16 16l4.5 4.5" />
  </Icon>
)

// Account page and avatar menu. Every icon takes an optional size.
type S = { size?: number }
export const UserIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M4 20c1.5-4 4.5-6 8-6s6.5 2 8 6" />
    <circle cx="12" cy="8" r="4" />
  </Icon>
)
export const PasswordIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <rect x="4" y="10" width="16" height="11" rx="2" />
    <path d="M8 10V7a4 4 0 0 1 8 0v3" />
  </Icon>
)
export const ShieldIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z" />
    <path d="M9 12l2 2 4-4" />
  </Icon>
)
export const ShieldAlertIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z" />
    <path d="M12 8.5v4M12 15.5h.01" />
  </Icon>
)
export const DevicesIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <rect x="3" y="5" width="13" height="10" rx="1.5" />
    <path d="M1.5 18h16" />
    <rect x="18" y="9" width="4.5" height="10" rx="1" />
  </Icon>
)
export const KeyIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <circle cx="8" cy="15" r="4" />
    <path d="M10.8 12.2L20 3M16 7l3 3M14 9l2 2" />
  </Icon>
)
export const PhoneIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <rect x="7" y="2.5" width="10" height="19" rx="2" />
    <path d="M11 18.5h2" />
  </Icon>
)
export const LaptopIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <rect x="4" y="5" width="16" height="11" rx="1.5" />
    <path d="M2 19h20" />
  </Icon>
)
export const ListIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M9 6h11M9 12h11M9 18h11M4 6h.01M4 12h.01M4 18h.01" />
  </Icon>
)
export const LinkIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1" />
    <path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" />
  </Icon>
)
export const ExternalIcon = ({ size = 16 }: S) => (
  <Icon size={size}>
    <path d="M14 4h6v6" />
    <path d="M20 4l-9 9" />
    <path d="M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5" />
  </Icon>
)
export const UsersIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <circle cx="9" cy="8" r="3.5" />
    <path d="M2.5 20c1-3.5 3.5-5.5 6.5-5.5s5.5 2 6.5 5.5" />
    <path d="M16 4.5a3.5 3.5 0 0 1 0 7M18 14.5c2 .7 3.2 2.5 3.8 5" />
  </Icon>
)
export const TagIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M3 12V4h8l10 10-8 8z" />
    <circle cx="7.5" cy="8.5" r="1.2" />
  </Icon>
)
export const DownloadIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M12 3v12M7 10l5 5 5-5M4 20h16" />
  </Icon>
)
export const UploadIcon = ({ size = 22 }: S) => (
  <Icon size={size}>
    <path d="M12 16V4M7 9l5-5 5 5M4 20h16" />
  </Icon>
)
export const ImageIcon = ({ size = 22 }: S) => (
  <Icon size={size}>
    <rect x="3" y="4" width="18" height="16" rx="2" />
    <circle cx="9" cy="10" r="1.6" />
    <path d="M21 16l-5-5-9 9" />
  </Icon>
)
export const LogoutIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M15 4h3a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2h-3" />
    <path d="M10 16l-4-4 4-4M6 12h10" />
  </Icon>
)
export const TickIcon = ({ size = 15 }: S) => (
  <Icon size={size}>
    <path d="M5 12.5l4.5 4.5L19 7.5" />
  </Icon>
)

export const SunIcon = ({ size = 16 }: { size?: number }) => (
  <Icon size={size}>
    <circle cx="12" cy="12" r="4" />
    <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
  </Icon>
)
export const MoonIcon = ({ size = 16 }: { size?: number }) => (
  <Icon size={size}>
    <path d="M20 14.5A8 8 0 1 1 9.5 4a6.5 6.5 0 0 0 10.5 10.5z" />
  </Icon>
)
export const MonitorIcon = ({ size = 16 }: { size?: number }) => (
  <Icon size={size}>
    <rect x="3" y="4" width="18" height="12" rx="2" />
    <path d="M8 20h8M12 16v4" />
  </Icon>
)
export const LibrariesIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M4 20h16M6 20V5h3v15M11 20V4h3v16M16 20l2-12 3 .5-2 11.5" />
  </Icon>
)
export const ConvertIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M4 8h13l-3-3M20 16H7l3 3" />
  </Icon>
)
export const PlusIcon = ({ size = 16 }: S) => (
  <Icon size={size}>
    <path d="M12 5v14M5 12h14" />
  </Icon>
)
export const CopyIcon = ({ size = 16 }: S) => (
  <Icon size={size}>
    <rect x="9" y="9" width="11" height="11" rx="2" />
    <path d="M5 15V6a2 2 0 0 1 2-2h8" />
  </Icon>
)
export const EreaderIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <rect x="5" y="2.5" width="14" height="19" rx="2" />
    <path d="M9 7h6M9 10.5h6M9 14h3" />
  </Icon>
)
export const DictionaryIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M5 4.5A1.5 1.5 0 0 1 6.5 3H19v15H6.5A1.5 1.5 0 0 0 5 19.5v-15z" />
    <path d="M5 19.5A1.5 1.5 0 0 0 6.5 21H19v-3" />
    <path d="M9 8h6M9 11.5h4" />
  </Icon>
)
/** A circle with an arrow down: save to this device. */
export const OfflineIcon = ({ size = 16 }: S) => (
  <Icon size={size}>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 7.5v8M8.5 12.5l3.5 3.5 3.5-3.5" />
  </Icon>
)
/** Reading aloud. */
export const HeadphonesIcon = ({ size = 16 }: S) => (
  <Icon size={size}>
    <path d="M4 17v-5a8 8 0 0 1 16 0v5" />
    <path d="M4 14h3v6H6a2 2 0 0 1-2-2zM20 14h-3v6h1a2 2 0 0 0 2-2z" />
  </Icon>
)
/** The share symbol of iOS: a box with an arrow leaving it upwards. */
export const ShareIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M12 15V4M8 8l4-4 4 4M7 11H6a1 1 0 0 0-1 1v7a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1v-7a1 1 0 0 0-1-1h-1" />
  </Icon>
)
export const TrashIcon = ({ size = 16 }: S) => (
  <Icon size={size}>
    <path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5" />
  </Icon>
)
export const WifiOffIcon = ({ size = 18 }: S) => (
  <Icon size={size}>
    <path d="M3 3l18 18M2 8.5A15 15 0 0 1 6 6M22 8.5A15 15 0 0 0 12 5M5.5 12.5a10 10 0 0 1 3-1.8M18.5 12.5a10 10 0 0 0-3.5-2M8.5 16a5 5 0 0 1 2-1M15.5 16a5 5 0 0 0-1-.9M12 20h.01" />
  </Icon>
)
