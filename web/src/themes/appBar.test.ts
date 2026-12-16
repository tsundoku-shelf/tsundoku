// Run with: node --test src/themes/appBar.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { appActionUrl, barIntentUrl, barKey, barVariants, toHex6 } from './appBar.ts'

test('toHex6 handles hex and rgb forms', () => {
  assert.equal(toHex6('#abc'), 'aabbcc')
  assert.equal(toHex6(' #F7F5F0 '), 'f7f5f0')
  assert.equal(toHex6('rgb(26, 25, 22)'), '1a1916')
  assert.equal(toHex6('rgb(255 0 128 / 50%)'), 'ff0080')
  assert.equal(toHex6('rgba(0,0,0,0.5)'), '000000')
  assert.equal(toHex6('red'), null)
  assert.equal(toHex6(''), null)
})

test('barVariants per mode', () => {
  assert.deepEqual(barVariants('light'), ['light', 'light'])
  assert.deepEqual(barVariants('dark'), ['dark', 'dark'])
  assert.deepEqual(barVariants('system'), ['light', 'dark'])
})

test('barIntentUrl matches the contract', () => {
  assert.equal(
    barIntentUrl('f7f5f0', '1a1916', 'https://b.example.com/shelf?x=1#a'),
    'intent://bar?light=f7f5f0&dark=1a1916&url=https%3A%2F%2Fb.example.com%2Fshelf%3Fx%3D1%23a#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;end',
  )
  assert.equal(barKey('f7f5f0', '1a1916'), 'f7f5f0/1a1916')
})

test('appActionUrl matches the contract', () => {
  assert.equal(appActionUrl('server'), 'intent://app/server#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;end')
  assert.equal(appActionUrl('update'), 'intent://app/update#Intent;scheme=tsundoku;package=io.github.tsundoku_shelf.tsundoku;end')
})
