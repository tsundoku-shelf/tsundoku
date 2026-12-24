// The system bars of the Android app. From version 2.0.0 the app has its own web view and reads the page's
// theme-color itself; nothing is sent to it. App versions 1.x (a Trusted Web Activity) cannot read it, Chrome
// colours their bars only from the launch intent: the page tells the app its colours and the app restarts
// the view. The legacy app takes the same link and applies the colours live.

/** Converts `#abc`, `#aabbcc` or `rgb(...)`/`rgba(...)` to six hex digits without '#', or null. */
export function toHex6(color: string): string | null {
  const c = color.trim().toLowerCase()
  let m = /^#([0-9a-f]{3})$/.exec(c)
  if (m) return m[1].split('').map((d) => d + d).join('')
  m = /^#([0-9a-f]{6})(?:[0-9a-f]{2})?$/.exec(c)
  if (m) return m[1]
  m = /^rgba?\(\s*([\d.]+)[\s,]+([\d.]+)[\s,]+([\d.]+)/.exec(c)
  if (m) {
    return [m[1], m[2], m[3]]
      .map((v) => Math.max(0, Math.min(255, Math.round(Number(v)))).toString(16).padStart(2, '0'))
      .join('')
  }
  return null
}

/** Which variants (light phone / dark phone) the bars show for a Tsundoku mode. */
export function barVariants(mode: string): ['light' | 'dark', 'light' | 'dark'] {
  if (mode === 'dark') return ['dark', 'dark']
  if (mode === 'light') return ['light', 'light']
  return ['light', 'dark']
}

export function barIntentUrl(light: string, dark: string, pageUrl: string): string {
  return `intent://bar?light=${light}&dark=${dark}&url=${encodeURIComponent(pageUrl)}#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;end`
}

export const barKey = (light: string, dark: string) => `${light}/${dark}`

/** Deep link that opens one of the app's own screens: change server, or check for updates. */
export function appActionUrl(action: 'server' | 'update'): string {
  return `intent://app/${action}#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;end`
}
