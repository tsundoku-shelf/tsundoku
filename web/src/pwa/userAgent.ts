// The legacy Android app (Android 5 to 7) shows the web app in its own browser engine (GeckoView). It has
// no `android-app://` referrer; it marks itself at the end of the user agent instead.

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
