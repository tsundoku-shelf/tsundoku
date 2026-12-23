import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isLegacyAndroidApp } from './userAgent.ts'

test('isLegacyAndroidApp recognises only the legacy app user agent', () => {
  const firefox = 'Mozilla/5.0 (Android 7.1; Mobile; rv:144.0) Gecko/144.0 Firefox/144.0'
  assert.equal(isLegacyAndroidApp(`${firefox} TsundokuLegacy/1.0.0`), true)
  assert.equal(isLegacyAndroidApp(firefox), false)
  assert.equal(isLegacyAndroidApp('Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/131.0 Mobile Safari/537.36'), false)
})
