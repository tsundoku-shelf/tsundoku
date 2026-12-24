import assert from 'node:assert/strict'
import { test } from 'node:test'
import { isAndroidViewApp, isLegacyAndroidApp, isOldAndroid } from './userAgent.ts'

test('isLegacyAndroidApp recognises only the legacy app user agent', () => {
  const firefox = 'Mozilla/5.0 (Android 7.1; Mobile; rv:144.0) Gecko/144.0 Firefox/144.0'
  assert.equal(isLegacyAndroidApp(`${firefox} TsundokuLegacy/1.0.0`), true)
  assert.equal(isLegacyAndroidApp(firefox), false)
  assert.equal(isLegacyAndroidApp('Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/131.0 Mobile Safari/537.36'), false)
})

test('isAndroidViewApp recognises only the web view app user agent', () => {
  const webView = 'Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0 Mobile Safari/537.36'
  assert.equal(isAndroidViewApp(`${webView} TsundokuAndroid/2.0.0`), true)
  assert.equal(isAndroidViewApp(webView), false)
  assert.equal(isAndroidViewApp(`${webView} TsundokuLegacy/1.0.0`), false)
  assert.equal(isLegacyAndroidApp(`${webView} TsundokuAndroid/2.0.0`), false)
})

test('isOldAndroid is true only below Android 8', () => {
  const chrome = (os: string) => `Mozilla/5.0 (${os}) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/108.0.0.0 Safari/537.36`
  const silk = 'Mozilla/5.0 (Linux; Android 5.1.1; KFSUWI) AppleWebKit/537.36 (KHTML, like Gecko) Silk/108.4.1 like Chrome/108.0.5359.128 Safari/537.36'
  assert.equal(isOldAndroid(silk), true)
  assert.equal(isOldAndroid(chrome('Linux; Android 5.1.1')), true)
  assert.equal(isOldAndroid(chrome('Linux; Android 7.0')), true)
  assert.equal(isOldAndroid('Mozilla/5.0 (Android 7.1; Mobile; rv:144.0) Gecko/144.0 Firefox/144.0'), true)
  assert.equal(isOldAndroid(chrome('Linux; Android 8.0.0')), false)
  assert.equal(isOldAndroid(chrome('Linux; Android 10; K')), false)
  assert.equal(isOldAndroid(chrome('Linux; Android 14')), false)
  assert.equal(isOldAndroid(chrome('X11; Linux x86_64')), false)
})
