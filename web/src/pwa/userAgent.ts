// The Android apps that show the web app in their own view have no `android-app://` referrer; they mark
// themselves at the end of the user agent instead: the app from version 2.0.0 (Android System WebView) and
// the legacy app for Android 5 to 7 (GeckoView). App versions 1.x are a Trusted Web Activity, see install.ts.

/** Whether the user agent is the one of the Android app with its own web view: it ends with `TsundokuAndroid/<version>`. */
export const isAndroidViewApp = (ua: string) => /\sTsundokuAndroid\/\S+$/.test(ua)

/** Whether the user agent is the one of the legacy Android app: it ends with `TsundokuLegacy/<version>`. */
export const isLegacyAndroidApp = (ua: string) => /\sTsundokuLegacy\//.test(ua)

/**
 * Whether the user agent is an Android older than 8: those get the legacy app. Newer Chrome reports a
 * fixed "Android 10" whatever the device runs; such a device gets the normal app, which works from
 * Android 7 (minSdk 24). public/old-browser.js repeats this rule in ES5.
 */
export const isOldAndroid = (ua: string) => {
  const version = /Android (\d+)/.exec(ua)
  return version !== null && Number(version[1]) < 8
}
