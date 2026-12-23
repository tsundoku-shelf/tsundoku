/** SQLite-style timestamps ("2026-01-02 03:04:05") are UTC without a zone. */
export function parseTime(s: string): Date {
  return new Date(/[zZ]|[+-]\d\d:?\d\d$/.test(s) ? s : s.replace(' ', 'T') + 'Z')
}

/**
 * "3 hours ago" in the given language, in the biggest unit from years down to minutes; "now" below a minute.
 * An invalid date gives `invalid`, or "now" without it.
 */
export function relativeTimeByUnit(iso: string, lang: string, now = Date.now(), invalid?: string): string {
  const secs = Math.round((new Date(iso).getTime() - now) / 1000)
  if (Number.isNaN(secs) && invalid !== undefined) return invalid
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  const steps: [Intl.RelativeTimeFormatUnit, number][] = [
    ['year', 31536000],
    ['month', 2592000],
    ['week', 604800],
    ['day', 86400],
    ['hour', 3600],
    ['minute', 60],
  ]
  for (const [unit, size] of steps) {
    if (Math.abs(secs) >= size) return rtf.format(Math.round(secs / size), unit)
  }
  return rtf.format(0, 'second')
}

/**
 * Minutes, hours or days from `at`; a medium date from eight days on. Below 45 seconds `justNow`, or "now"
 * in the given language. An invalid date throws.
 */
export function relativeTimeOrDate(date: Date, at: number, lang: string, justNow?: string): string {
  const secs = (date.getTime() - at) / 1000
  const rtf = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  if (Math.abs(secs) < 45) return justNow ?? rtf.format(0, 'second')
  const mins = Math.round(secs / 60)
  if (Math.abs(mins) < 60) return rtf.format(mins, 'minute')
  const hours = Math.round(secs / 3600)
  if (Math.abs(hours) < 24) return rtf.format(hours, 'hour')
  const days = Math.round(secs / 86400)
  if (Math.abs(days) < 8) return rtf.format(days, 'day')
  return new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(date)
}
