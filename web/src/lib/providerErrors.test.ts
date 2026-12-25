import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import i18next from 'i18next'
import { canRetry, failureSummary, providerText } from './providerErrors.ts'

const load = (lang: string) => JSON.parse(readFileSync(new URL(`../locales/${lang}.json`, import.meta.url), 'utf8'))
await i18next.init({ lng: 'de', interpolation: { escapeValue: false }, resources: { de: { translation: load('de') } } })
const t = i18next.t

test('a blocked provider says when it is asked again, in whole minutes', () => {
  assert.equal(providerText(t, 'provider_blocked', 'Goodreads', 3599),
    'Goodreads weist automatische Anfragen ab. Tsundoku versucht es frühestens in 60 Minuten wieder. Nimm solange einen anderen Anbieter.')
  assert.match(providerText(t, 'provider_busy', 'Goodreads', 30)!, /in 1 Minute wieder\./)
  assert.equal(providerText(t, 'provider_blocked', 'Goodreads'), 'Goodreads weist automatische Anfragen ab. Nimm solange einen anderen Anbieter.')
})

test('other codes are not provider errors', () => {
  assert.equal(providerText(t, 'timeout', 'Goodreads'), null)
  assert.equal(providerText(t, undefined, 'Goodreads'), null)
})

test('only unreachable and failed providers are worth a retry', () => {
  assert.ok(canRetry('provider_unreachable') && canRetry('provider_failed'))
  assert.ok(!canRetry('provider_blocked') && !canRetry('provider_busy') && !canRetry(undefined))
})

test('the summary groups providers by reason', () => {
  assert.equal(failureSummary(t, 'de', [{ name: 'X' }, { name: 'Goodreads', code: 'provider_blocked' }]),
    'Goodreads weist automatische Anfragen ab. Keine Antwort von: X.')
  assert.equal(failureSummary(t, 'de', [{ name: 'Goodreads', code: 'provider_blocked' }, { name: 'Kobo', code: 'provider_blocked' }]),
    'Goodreads und Kobo weisen automatische Anfragen ab.')
})
