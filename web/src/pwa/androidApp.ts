import { isOldAndroid } from './userAgent.ts'

// The Android app is not on Google Play yet: it is downloaded from the GitHub releases.
export const ANDROID_APK_URL = 'https://github.com/tsundoku-shelf/tsundoku-android/releases/latest/download/tsundoku_android.apk'
// Separate app for Android 5 to 7 with its own browser engine. It has no connect deep link.
export const ANDROID_LEGACY_APK_URL = 'https://github.com/tsundoku-shelf/tsundoku-android/releases/latest/download/tsundoku_legacy_android.apk'
export const ANDROID_RELEASE_URL = 'https://github.com/tsundoku-shelf/tsundoku-android/releases/latest'

/** The APK for this device. */
export const apkUrl = (ua: string) => (isOldAndroid(ua) ? ANDROID_LEGACY_APK_URL : ANDROID_APK_URL)

/** Deep link that opens the app's connect screen with this server filled in; without the app, the release page opens. */
export function connectAppUrl(server: string): string {
  return `intent://app/connect?server=${encodeURIComponent(server)}#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;S.browser_fallback_url=${encodeURIComponent(ANDROID_RELEASE_URL)};end`
}
