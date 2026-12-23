// The legacy Android app (Android 5 to 7) shows the web app in its own browser engine (GeckoView). It has
// no `android-app://` referrer; it marks itself at the end of the user agent instead.

/** Whether the user agent is the one of the legacy Android app: it ends with `TsundokuLegacy/<version>`. */
export const isLegacyAndroidApp = (ua: string) => /\sTsundokuLegacy\//.test(ua)
