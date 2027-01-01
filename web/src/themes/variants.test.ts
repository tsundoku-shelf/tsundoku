// Run with: node --test src/themes/variants.test.ts
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { test } from 'node:test'
import { runInNewContext } from 'node:vm'
import { baseTheme, dataAttrs, isTheme, normalizeTheme, themes, variants, variantsOf } from './variants.ts'

const ids = [...themes.map((t) => t.id), ...variants.map((v) => v.id)]

test('known ids are kept, unknown ones fall back to papier', () => {
  for (const id of ids) {
    assert.equal(isTheme(id), true)
    assert.equal(normalizeTheme(id), id)
    assert.match(id, /^[a-z][a-z0-9-]{0,31}$/)
  }
  for (const id of ['', 'tusche-neon', 'dots', null, undefined]) {
    assert.equal(isTheme(id), false)
    assert.equal(normalizeTheme(id), 'papier')
  }
})

test('dataAttrs splits a variant into theme and palette', () => {
  assert.deepEqual(dataAttrs('papier'), { theme: 'papier' })
  assert.deepEqual(dataAttrs('tusche'), { theme: 'tusche' })
  assert.deepEqual(dataAttrs('tusche-dots'), { theme: 'tusche', palette: 'dots' })
  assert.deepEqual(dataAttrs('tusche-woodcut'), { theme: 'tusche', palette: 'woodcut' })
  assert.deepEqual(dataAttrs('nope'), { theme: 'papier' })
})

test('variants per base theme', () => {
  assert.equal(baseTheme('tusche-woodcut'), 'tusche')
  assert.deepEqual(variantsOf('tusche-dots').map((v) => v.id), ['tusche', 'tusche-dots', 'tusche-woodcut'])
  assert.deepEqual(variantsOf('papier'), [])
})

test('theme-init.js sets the same attributes before the first paint', () => {
  const script = readFileSync(new URL('../../public/theme-init.js', import.meta.url), 'utf8')
  for (const id of ids) {
    for (const mode of ['light', 'dark']) {
      const dataset: Record<string, string> = {}
      const meta = { content: '' }
      runInNewContext(script, {
        localStorage: { getItem: (k: string) => (k === 'tsundoku.theme' ? id : mode) },
        document: {
          documentElement: { dataset, setAttribute: (k: string, v: string) => (dataset[k.replace('data-', '')] = v) },
          querySelector: () => meta,
        },
        window: {},
      })
      const { theme, palette } = dataAttrs(id)
      assert.equal(dataset.theme, theme)
      assert.equal(dataset.palette, palette)
      if (palette === 'woodcut') assert.equal(meta.content, mode === 'dark' ? '#0f1420' : '#1f2d4d')
    }
  }
})
