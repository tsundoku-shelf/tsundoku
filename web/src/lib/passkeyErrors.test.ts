import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import i18next from 'i18next'
import { ceremony, isCancelled, PasskeyError, passkeyErrorText } from './passkeyErrors.ts'

const load = (lang: string) => JSON.parse(readFileSync(new URL(`../locales/${lang}.json`, import.meta.url), 'utf8'))
await i18next.init({ lng: 'de', interpolation: { escapeValue: false }, resources: { de: { translation: load('de') } } })
const t = i18next.t

const dom = (name: string) => new DOMException('boom', name)
const text = (step: 'create' | 'get', name: string) => passkeyErrorText(t, new PasskeyError(step, dom(name)))

test('a passkey that already exists is explained without the technical name', () => {
  assert.equal(text('create', 'InvalidStateError'), 'Auf diesem Gerät oder in seinem Passwortmanager gibt es schon einen Passkey für dein Konto. Du kannst dich damit anmelden.')
})

test('other ceremony errors name the reason and the technical name', () => {
  for (const step of ['create', 'get'] as const) {
    assert.equal(text(step, 'SecurityError'), 'Das Gerät erlaubt für diese Adresse keine Passkeys. (SecurityError)')
    for (const name of ['NotSupportedError', 'ConstraintError']) {
      assert.equal(text(step, name), `${t('errors.passkeyUnsupported')} (${name})`)
    }
  }
  assert.equal(text('create', 'UnknownError'), `${t('errors.passkeyRegister')} (UnknownError)`)
  assert.equal(text('get', 'UnknownError'), `${t('errors.passkeyLogin')} (UnknownError)`)
  assert.equal(text('get', 'InvalidStateError'), `${t('errors.passkeyLogin')} (InvalidStateError)`)
})

test('a ceremony wraps what the browser throws and logs it once', async (c) => {
  const warn = c.mock.method(console, 'warn', () => {})
  const cause = dom('SecurityError')
  await assert.rejects(ceremony('create', () => Promise.reject(cause)), (err) => {
    assert.ok(err instanceof PasskeyError)
    assert.equal(err.step, 'create')
    assert.equal(err.name, 'SecurityError')
    assert.equal(err.message, 'boom')
    assert.equal(err.cause, cause)
    return true
  })
  assert.equal(warn.mock.callCount(), 1)
  assert.deepEqual(warn.mock.calls[0].arguments.slice(1), ['SecurityError', 'boom'])
})

test('cancelled and aborted dialogs stay cancelled when wrapped, and are not logged', async (c) => {
  const warn = c.mock.method(console, 'warn', () => {})
  for (const name of ['NotAllowedError', 'AbortError']) {
    assert.equal(isCancelled(dom(name)), true)
    await assert.rejects(ceremony('get', () => Promise.reject(dom(name))), isCancelled)
  }
  assert.equal(warn.mock.callCount(), 0)
  assert.equal(isCancelled(new PasskeyError('get', dom('SecurityError'))), false)
  assert.equal(isCancelled(new TypeError('Failed to fetch')), false)
})
