// The Android app is not on Google Play yet: it is downloaded from the GitHub releases.
export const ANDROID_APK_URL = 'https://github.com/tsundoku-shelf/tsundoku-android/releases/latest/download/tsundoku_android.apk'
export const ANDROID_RELEASE_URL = 'https://github.com/tsundoku-shelf/tsundoku-android/releases/latest'

/** Deep link that opens the app's connect screen with this server filled in; without the app, the release page opens. */
export function connectAppUrl(server: string): string {
  return `intent://app/connect?server=${encodeURIComponent(server)}#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;S.browser_fallback_url=${encodeURIComponent(ANDROID_RELEASE_URL)};end`
}
