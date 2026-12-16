// Installing the app on the home screen. Chromium (Android, desktop) offers `beforeinstallprompt`,
// which has to be captured early because it fires once, soon after the page loaded: this module is
// imported first in main.tsx. Safari on iOS has no such event; the app shows the steps instead.
import { useSyncExternalStore } from 'react'

/** The non-standard event Chromium fires when the app is installable. */
type InstallPromptEvent = Event & { prompt(): Promise<void>; userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }> }

export type InstallState = {
  /** The browser can show its own install dialog. */
  canPrompt: boolean
  /** Opened from the home screen (display-mode standalone, or `navigator.standalone` on iOS). */
  isStandalone: boolean
  /** iPhone or iPad: installing is Share, then "Add to Home Screen". */
  isIOS: boolean
}

// Inside the Android app (a Trusted Web Activity) the first navigation has an `android-app://` referrer.
// It is only set then, so it is remembered for the rest of the session.
export const isAndroidApp = () => {
  try {
    if (document.referrer.startsWith('android-app://')) sessionStorage.setItem('tsundoku.twa', '1')
    return sessionStorage.getItem('tsundoku.twa') === '1'
  } catch {
    return document.referrer.startsWith('android-app://')
  }
}

const standalone = () =>
  isAndroidApp() ||
  (typeof matchMedia === 'function' && (matchMedia('(display-mode: standalone)').matches || matchMedia('(display-mode: fullscreen)').matches || matchMedia('(display-mode: minimal-ui)').matches)) ||
  (navigator as Navigator & { standalone?: boolean }).standalone === true

// iPadOS 13+ calls itself a Mac; a Mac with a touch screen is an iPad.
const ios = () => /iPad|iPhone|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)

let deferred: InstallPromptEvent | null = null
let state: InstallState = { canPrompt: false, isStandalone: standalone(), isIOS: ios() }
const listeners = new Set<() => void>()

function update(patch: Partial<InstallState>) {
  state = { ...state, ...patch }
  listeners.forEach((fn) => fn())
}

window.addEventListener('beforeinstallprompt', (e) => {
  e.preventDefault() // no mini-infobar; the app offers its own entry
  deferred = e as InstallPromptEvent
  update({ canPrompt: true })
})
window.addEventListener('appinstalled', () => {
  deferred = null
  update({ canPrompt: false, isStandalone: true })
})
if (typeof matchMedia === 'function') {
  matchMedia('(display-mode: standalone)').addEventListener('change', () => update({ isStandalone: standalone() }))
}

const subscribe = (fn: () => void) => {
  listeners.add(fn)
  return () => void listeners.delete(fn)
}

export const useInstall = () => useSyncExternalStore(subscribe, () => state)

/** Shows the browser's install dialog. Resolves to whether the user accepted; false without a dialog. */
export async function promptInstall(): Promise<boolean> {
  const e = deferred
  if (!e) return false
  deferred = null
  update({ canPrompt: false })
  await e.prompt()
  const { outcome } = await e.userChoice
  return outcome === 'accepted'
}

/** Whether an install entry makes sense here: not installed yet, and a dialog or steps to offer. */
export const installable = (s: InstallState) => !s.isStandalone && (s.canPrompt || s.isIOS)
