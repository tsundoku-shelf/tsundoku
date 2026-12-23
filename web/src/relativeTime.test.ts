import assert from 'node:assert/strict'
import { test } from 'node:test'
import { relativeTime } from './requests.ts'

const now = Date.parse('2026-06-15T12:00:00Z')
const at = (secs: number) => new Date(now + secs * 1000).toISOString()
const ago = (secs: number, lang = 'en') => relativeTime(at(-secs), lang, now)

test('relativeTime says "now" below a minute', () => {
  for (const secs of [0, 1, 45, 59]) {
    assert.equal(ago(secs), 'now', `${secs} s ago`)
    assert.equal(relativeTime(at(secs), 'en', now), 'now', `in ${secs} s`)
  }
  assert.equal(ago(0, 'de'), 'jetzt')
})

test('relativeTime takes the biggest unit that fits', () => {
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

test('relativeTime handles future times', () => {
  assert.equal(relativeTime(at(60), 'en', now), 'in 1 minute')
  assert.equal(relativeTime(at(900), 'en', now), 'in 15 minutes')
  assert.equal(relativeTime(at(86400), 'en', now), 'tomorrow')
  assert.equal(relativeTime(at(31536000), 'en', now), 'next year')
})

test('relativeTime rounds to whole seconds first, then to the unit', () => {
  assert.equal(relativeTime(new Date(now - 59_500).toISOString(), 'en', now), 'now')
  assert.equal(relativeTime(new Date(now - 59_501).toISOString(), 'en', now), '1 minute ago')
  assert.equal(ago(89), '1 minute ago')
  // Halves round towards the future.
  assert.equal(ago(90), '1 minute ago')
  assert.equal(relativeTime(at(90), 'en', now), 'in 2 minutes')
})

test('relativeTime says "now" for an invalid date', () => {
  assert.equal(relativeTime('', 'en', now), 'now')
  assert.equal(relativeTime('not a date', 'en', now), 'now')
})
