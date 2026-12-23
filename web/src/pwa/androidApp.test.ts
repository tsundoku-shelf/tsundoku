import assert from 'node:assert/strict'
import { test } from 'node:test'
import { ANDROID_APK_URL, ANDROID_LEGACY_APK_URL, ANDROID_RELEASE_URL, apkUrl, connectAppUrl } from './androidApp.ts'

test('connectAppUrl encodes the server and sets the release page as fallback', () => {
  const url = connectAppUrl('https://books.example.com:8443')
  assert.ok(url.startsWith('intent://app/connect?server=https%3A%2F%2Fbooks.example.com%3A8443#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;'))
  assert.ok(url.endsWith(`S.browser_fallback_url=${encodeURIComponent(ANDROID_RELEASE_URL)};end`))
})

test('apkUrl picks the legacy APK below Android 8', () => {
  assert.equal(apkUrl('Mozilla/5.0 (Linux; Android 5.1.1; KFSUWI) Silk/108.4.1'), ANDROID_LEGACY_APK_URL)
  assert.equal(apkUrl('Mozilla/5.0 (Linux; Android 14) Chrome/131.0'), ANDROID_APK_URL)
})
