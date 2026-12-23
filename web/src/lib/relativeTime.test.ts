import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseTime, relativeTimeByUnit, relativeTimeOrDate } from './relativeTime.ts'

const now = Date.parse('2026-06-15T12:00:00Z')
const at = (secs: number) => new Date(now + secs * 1000).toISOString()
const ago = (secs: number, lang = 'en') => relativeTimeByUnit(at(-secs), lang, now)

test('relativeTimeByUnit says "now" below a minute', () => {
  for (const secs of [0, 1, 45, 59]) {
    assert.equal(ago(secs), 'now', `${secs} s ago`)
    assert.equal(relativeTimeByUnit(at(secs), 'en', now), 'now', `in ${secs} s`)
  }
  assert.equal(ago(0, 'de'), 'jetzt')
})

test('relativeTimeByUnit takes the biggest unit that fits', () => {
  assert.equal(ago(60), '1 minute ago')
  assert.equal(ago(3599), '60 minutes ago')
  assert.equal(ago(3600), '1 hour ago')
  assert.equal(ago(86399), '24 hours ago')
  assert.equal(ago(86400), 'yesterday')
  assert.equal(ago(604799), '7 days ago')
  assert.equal(ago(604800), 'last week')
  assert.equal(ago(2591999), '4 weeks ago')
  assert.equal(ago(2592000), 'last month')
  assert.equal(ago(31535999), '12 months ago')
  assert.equal(ago(31536000), 'last year')
  assert.equal(ago(3 * 31536000, 'de'), 'vor 3 Jahren')
})

test('relativeTimeByUnit handles future times', () => {
  assert.equal(relativeTimeByUnit(at(60), 'en', now), 'in 1 minute')
  assert.equal(relativeTimeByUnit(at(900), 'en', now), 'in 15 minutes')
  assert.equal(relativeTimeByUnit(at(86400), 'en', now), 'tomorrow')
  assert.equal(relativeTimeByUnit(at(31536000), 'en', now), 'next year')
})

test('relativeTimeByUnit rounds to whole seconds first, then to the unit', () => {
  assert.equal(relativeTimeByUnit(new Date(now - 59_500).toISOString(), 'en', now), 'now')
  assert.equal(relativeTimeByUnit(new Date(now - 59_501).toISOString(), 'en', now), '1 minute ago')
  assert.equal(ago(89), '1 minute ago')
  // Halves round towards the future.
  assert.equal(ago(90), '1 minute ago')
  assert.equal(relativeTimeByUnit(at(90), 'en', now), 'in 2 minutes')
})

test('relativeTimeByUnit says "now" for an invalid date', () => {
  assert.equal(relativeTimeByUnit('', 'en', now), 'now')
  assert.equal(relativeTimeByUnit('not a date', 'en', now), 'now')
})

test('relativeTimeByUnit gives the given text for an invalid date', () => {
  // metadata.ts shows nothing then.
  assert.equal(relativeTimeByUnit('', 'en', now, ''), '')
  assert.equal(relativeTimeByUnit('not a date', 'en', now, ''), '')
  assert.equal(relativeTimeByUnit(at(-60), 'en', now, ''), '1 minute ago')
})

const orDate = (secs: number, justNow?: string, lang = 'en') => relativeTimeOrDate(new Date(now + secs * 1000), now, lang, justNow)

test('relativeTimeOrDate says just now below 45 seconds', () => {
  for (const secs of [0, 44, -44.999]) {
    assert.equal(orDate(secs), 'now', `${secs} s`)
    assert.equal(orDate(secs, 'just now'), 'just now', `${secs} s`)
  }
  assert.equal(orDate(0, ''), '')
  assert.equal(orDate(0, undefined, 'de'), 'jetzt')
  assert.equal(orDate(-45), '1 minute ago')
  assert.equal(orDate(45), 'in 1 minute')
})

test('relativeTimeOrDate counts minutes, hours and days', () => {
  assert.equal(orDate(-90, 'x'), '1 minute ago')
  assert.equal(orDate(-3569), '59 minutes ago')
  // Halves round towards the future.
  assert.equal(orDate(-3570), '59 minutes ago')
  assert.equal(orDate(-3571), '1 hour ago')
  assert.equal(orDate(-84599), '23 hours ago')
  assert.equal(orDate(-84600), '23 hours ago')
  assert.equal(orDate(-84601), 'yesterday')
  assert.equal(orDate(-7 * 86400), '7 days ago')
  assert.equal(orDate(7 * 86400), 'in 7 days')
})

test('relativeTimeOrDate gives a medium date from eight days on', () => {
  const date = (lang: string, secs: number) => new Intl.DateTimeFormat(lang, { dateStyle: 'medium' }).format(new Date(now + secs * 1000))
  assert.equal(orDate(-7.5 * 86400), '7 days ago')
  for (const secs of [-7.5 * 86400 - 1, 7.5 * 86400, -8 * 86400, 30 * 86400]) {
    assert.equal(orDate(secs, 'x'), date('en', secs))
    assert.equal(orDate(secs, 'x', 'de'), date('de', secs))
  }
  assert.equal(orDate(-30 * 86400, 'x'), 'May 16, 2026')
})

test('relativeTimeOrDate throws for an invalid date', () => {
  assert.throws(() => relativeTimeOrDate(new Date('x'), now, 'en', 'just now'), RangeError)
})

test('parseTime reads timestamps without a zone as UTC', () => {
  const utc = Date.UTC(2026, 0, 2, 3, 4, 5)
  assert.equal(parseTime('2026-01-02 03:04:05').getTime(), utc)
  assert.equal(parseTime('2026-01-02T03:04:05').getTime(), utc)
  assert.equal(parseTime('2026-01-02T03:04:05Z').getTime(), utc)
  assert.equal(parseTime('2026-01-02T03:04:05z').getTime(), utc)
  assert.equal(parseTime('2026-01-02T05:04:05+02:00').getTime(), utc)
  assert.equal(parseTime('2026-01-02T01:04:05-0200').getTime(), utc)
  assert.ok(Number.isNaN(parseTime('').getTime()))
  assert.ok(Number.isNaN(parseTime('not a date').getTime()))
})
