import type { ReactNode } from 'react'
import type { MediaKind } from '../api/libraries'

/** Icon outline per kind of library (24x24 grid). */
const KIND_ICON: Record<MediaKind, string> = {
  book: 'M3 6c3-1 6-1 9 1 3-2 6-2 9-1v12c-3-1-6-1-9 1-3-2-6-2-9-1z M12 7v12',
  manga: 'M4 4h16v16H4z M4 11h9 M13 4v16 M13 15h7',
  comic: 'M4 5h16v10H10l-5 4v-4H4z',
}

function Svg({ size, children, className }: { size: number; children: ReactNode; className?: string }) {
  return (
    <svg className={className} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      {children}
    </svg>
  )
}

export const KindIcon = ({ kind, size = 15 }: { kind: MediaKind; size?: number }) => (
  <Svg size={size}>
    <path d={KIND_ICON[kind]} />
  </Svg>
)
export const ModeIcon = ({ managed, size = 15 }: { managed: boolean; size?: number }) => (
  <Svg size={size}>
    <path d={managed ? 'M4 7h16M4 12h10M4 17h6 M17 14l3 3-3 3' : 'M6 11V8a6 6 0 0 1 12 0v3 M5 11h14v10H5z'} />
  </Svg>
)
export const FolderIcon = ({ size = 18 }: { size?: number }) => (
  <Svg size={size}>
    <path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H9l2 2.5h8.5A1.5 1.5 0 0 1 21 9v8.5a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z" />
  </Svg>
)
export const FolderPlusIcon = () => (
  <Svg size={16}>
    <path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H9l2 2.5h8.5A1.5 1.5 0 0 1 21 9v8.5a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z" />
    <path d="M12 10.5v5M9.5 13h5" />
  </Svg>
)
export const RescanIcon = ({ spin = false }: { spin?: boolean }) => (
  <Svg size={16} className={spin ? 'lb-spin' : undefined}>
    <path d="M20 12a8 8 0 1 1-2.3-5.6M20 4v4.5h-4.5" />
  </Svg>
)
export const ChevronIcon = () => (
  <Svg size={16}>
    <path d="M9 6l6 6-6 6" />
  </Svg>
)
export const ShieldOkIcon = () => (
  <Svg size={18}>
    <path d="M12 3l8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z" />
    <path d="M9 12l2 2 4-4" />
  </Svg>
)
export const TrashIcon = () => (
  <Svg size={16}>
    <path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13" />
  </Svg>
)
export const AlertIcon = () => (
  <Svg size={15}>
    <circle cx="12" cy="12" r="9" />
    <path d="M12 8v5M12 16h.01" />
  </Svg>
)
