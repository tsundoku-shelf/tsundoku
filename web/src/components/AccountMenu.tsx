import { useMutation } from '@tanstack/react-query'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Link, useLocation } from 'react-router'
import { api } from '../api/client'
import type { User } from '../api/account'
import { atLeast, useResetSession, useSetTheme } from '../auth'
import { forgetUser } from '../offline/session'
import { AndroidAppSheet } from '../pwa/AndroidAppSheet'
import { installable, offersAndroidApp, promptInstall, useInstall } from '../pwa/install'
import { InstallSheet } from '../pwa/InstallSheet'
import { themes } from '../themes'
import { baseTheme, dataAttrs, normalizeTheme, variantsOf } from '../themes/variants'
import { Avatar } from './Avatar'
import { ColorModeControl } from './ColorModeControl'
import { ConvertIcon, DictionaryIcon, DownloadIcon, LibrariesIcon, LogoutIcon, OfflineIcon, PhoneIcon, TagIcon, TickIcon, UserIcon, UsersIcon } from './icons'
import './accountmenu.css'
import { useBackClose } from './useBackClose'

/** The avatar in the header and the menu below it: account, theme switch, admin links, sign out. */
export function AccountMenu({ user }: { user: User }) {
  const { t } = useTranslation()
  const reduce = useReducedMotion()
  const { pathname } = useLocation()
  const reset = useResetSession()
  // Signing out also deletes the books saved on this device (shared devices).
  const logout = useMutation({
    mutationFn: () => api('POST', '/auth/logout'),
    onSuccess: forgetUser,
    onSettled: reset,
  })
  const install = useInstall()
  const [steps, setSteps] = useState(false)
  const [androidSheet, setAndroidSheet] = useState(false)
  const setTheme = useSetTheme()
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLDivElement>(null)
  const button = useRef<HTMLButtonElement>(null)
  const panel = useRef<HTMLDivElement>(null)
  useBackClose(open, () => setOpen(false))
  const name = user.display_name || user.username
  const theme = normalizeTheme(user.theme)
  const base = baseTheme(theme)
  const colours = variantsOf(theme)
  const admin = user.role === 'admin'

  const items = () => [...(panel.current?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])]
  const close = (refocus: boolean) => {
    setOpen(false)
    if (refocus) button.current?.focus()
  }

  useEffect(() => {
    if (!open) return
    items()[0]?.focus()
    const onPointer = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    const onFocus = (e: FocusEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onPointer)
    document.addEventListener('focusin', onFocus)
    return () => {
      document.removeEventListener('pointerdown', onPointer)
      document.removeEventListener('focusin', onFocus)
    }
  }, [open])

  const onKey = (e: KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.stopPropagation()
      close(true)
      return
    }
    if (e.key === 'Tab') return close(false)
    const list = items()
    const at = list.indexOf(document.activeElement as HTMLElement)
    const go = (i: number) => {
      e.preventDefault()
      list[(i + list.length) % list.length]?.focus()
    }
    if (e.key === 'ArrowDown') go(at + 1)
    else if (e.key === 'ArrowUp') go(at - 1)
    else if (e.key === 'Home') go(0)
    else if (e.key === 'End') go(list.length - 1)
  }
  // Arrow keys on the button open the menu, like a native one.
  const onButtonKey = (e: KeyboardEvent) => {
    if (e.key === 'ArrowDown' && !open) {
      e.preventDefault()
      setOpen(true)
    }
  }

  return (
    <div className="account-menu" ref={root}>
      <button
        ref={button}
        type="button"
        className={`account-btn${pathname === '/account' ? ' current' : ''}`}
        aria-label={t('nav.menu')}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls="account-panel"
        onClick={() => setOpen(!open)}
        onKeyDown={onButtonKey}
      >
        <Avatar user={user} size={44} />
      </button>
      <AnimatePresence>
        {open && (
          <motion.div
            ref={panel}
            id="account-panel"
            className="am-panel"
            role="menu"
            aria-label={t('nav.menu')}
            initial={reduce ? false : { opacity: 0, y: -6, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -4, scale: 0.98 }}
            transition={{ duration: 0.16, ease: [0.2, 0.8, 0.2, 1] }}
            onKeyDown={onKey}
          >
            <div className="am-head">
              <Avatar user={user} size={48} />
              <div className="am-who">
                <div className="am-name">{name}</div>
                <div className="am-sub">
                  @{user.username} · {t(`roles.${user.role}`)}
                </div>
              </div>
            </div>
            <Link to="/account" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
              <UserIcon />
              {t('nav.myAccount')}
            </Link>
            <Link to="/offline" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
              <OfflineIcon size={18} />
              {t('nav.onDevice')}
            </Link>
            {installable(install) && (
              <button
                type="button"
                role="menuitem"
                tabIndex={-1}
                className="am-item"
                onClick={() => {
                  close(false)
                  if (offersAndroidApp(install)) setAndroidSheet(true)
                  else if (install.canPrompt) void promptInstall()
                  else setSteps(true)
                }}
              >
                <PhoneIcon />
                {t(offersAndroidApp(install) ? 'nav.androidApp' : 'nav.install')}
              </button>
            )}
            {atLeast(user.role, 'librarian') && (
              <Link to="/conversions" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
                <ConvertIcon />
                {t('conversions.open')}
              </Link>
            )}
            <div className="am-label" id="am-appearance">
              {t('account.appearance')}
            </div>
            <div className="am-seg" role="group" aria-labelledby="am-appearance">
              {themes.map((th) => (
                <button
                  key={th.id}
                  type="button"
                  role="menuitemradio"
                  aria-checked={base === th.id}
                  tabIndex={-1}
                  className={base === th.id ? 'am-opt on' : 'am-opt'}
                  onClick={() => base !== th.id && setTheme.mutate(th.id)}
                >
                  <span className="am-swatch" data-theme={th.id} data-palette={base === th.id ? dataAttrs(theme).palette : undefined} aria-hidden="true" />
                  {t(th.labelKey)}
                </button>
              ))}
            </div>
            {colours.length > 0 && (
              <div className="am-seg am-colours" role="group" aria-label={t('themes.colours')}>
                {colours.map((v) => {
                  const a = dataAttrs(v.id)
                  return (
                    <button
                      key={v.id}
                      type="button"
                      role="menuitemradio"
                      aria-checked={theme === v.id}
                      tabIndex={-1}
                      className={theme === v.id ? 'am-opt on' : 'am-opt'}
                      onClick={() => theme !== v.id && setTheme.mutate(v.id)}
                    >
                      <span className="am-spines" data-theme={a.theme} data-palette={a.palette} aria-hidden="true">
                        <i />
                        <i />
                        <i />
                        <i />
                      </span>
                      <span className="am-colour-name">{t(v.labelKey)}</span>
                      {theme === v.id && <TickIcon size={13} />}
                    </button>
                  )
                })}
              </div>
            )}
            <div className="am-label" id="am-colormode">
              {t('colorMode.label')}
            </div>
            <div className="am-mode">
              <ColorModeControl user={user} menu labelledBy="am-colormode" />
            </div>
            {admin && (
              <>
                <div className="am-sep" role="separator" />
                <div className="am-label">{t('nav.admin')}</div>
                <Link to="/admin/users" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
                  <UsersIcon />
                  {t('nav.users')}
                </Link>
                <Link to="/admin/libraries" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
                  <LibrariesIcon />
                  {t('nav.libraries')}
                </Link>
                <Link to="/admin/metadata" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
                  <TagIcon />
                  {t('nav.metadata')}
                </Link>
                <Link to="/admin/dictionaries" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
                  <DictionaryIcon />
                  {t('nav.dictionaries')}
                </Link>
                <Link to="/admin/downloads" className="am-item" role="menuitem" tabIndex={-1} onClick={() => close(false)}>
                  <DownloadIcon />
                  {t('nav.downloads')}
                </Link>
              </>
            )}
            <div className="am-sep" role="separator" />
            <button type="button" role="menuitem" tabIndex={-1} className="am-item am-danger" onClick={() => logout.mutate()} disabled={logout.isPending}>
              <LogoutIcon />
              {t('nav.logout')}
            </button>
          </motion.div>
        )}
      </AnimatePresence>
      <InstallSheet open={steps} onClose={() => setSteps(false)} />
      <AndroidAppSheet open={androidSheet} onClose={() => setAndroidSheet(false)} />
    </div>
  )
}
