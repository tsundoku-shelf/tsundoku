// Installing the app on the home screen. Chromium (Android, desktop) offers `beforeinstallprompt`,
// which has to be captured early because it fires once, soon after the page loaded: this module is
// imported first in main.tsx. Safari on iOS has no such event; the app shows the steps instead.
import { useSyncExternalStore } from 'react'
import { isAndroidViewApp, isLegacyAndroidApp } from './userAgent'

/** The non-standard event Chromium fires when the app is installable. */
type InstallPromptEvent = Event & { prompt(): Promise<void>; userChoice: Promise<{ outcome: 'accepted' | 'dismissed' }> }

export type InstallState = {
  /** The browser can show its own install dialog. */
  canPrompt: boolean
  /** Opened from the home screen (display-mode standalone, or `navigator.standalone` on iOS). */
  isStandalone: boolean
  /** iPhone or iPad: installing is Share, then "Add to Home Screen". */
  isIOS: boolean
  /** Android (any browser): the native app is on offer. */
  isAndroid: boolean
}

// The Android app and the legacy app are told by their user agent. App versions 1.x are a Trusted Web
// Activity: there only the first navigation has an `android-app://` referrer, so it is remembered for the
// rest of the session.
export const isAndroidApp = () => {
  if (isAndroidViewApp(navigator.userAgent) || isLegacyAndroidApp(navigator.userAgent)) return true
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
let state: InstallState = { canPrompt: false, isStandalone: standalone(), isIOS: ios(), isAndroid: /Android/i.test(navigator.userAgent) }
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

/** Whether to offer the Android app: on Android, outside the app and not installed as a web app. */
export const offersAndroidApp = (s: InstallState) => s.isAndroid && !s.isStandalone

/** Whether an install entry makes sense here: not installed yet, and an app, dialog or steps to offer. */
export const installable = (s: InstallState) => !s.isStandalone && (s.canPrompt || s.isIOS || offersAndroidApp(s))
