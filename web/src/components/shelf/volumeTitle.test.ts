// Run with: node --test src/components/shelf/volumeTitle.test.ts
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { shortVolumeTitle, volumeDisplayTitle } from './volumeTitle.ts'

const cases: [string | null, string | null, string | null][] = [
  // [title, series, expected]
  ['Harry Potter und der Stein der Weisen', 'Harry Potter', 'Der Stein der Weisen'],
  ['Harry Potter and the Chamber of Secrets', 'Harry Potter', 'Chamber of Secrets'],
  ['Narutoshippuden', 'Naruto', 'Narutoshippuden'],
  ['Band 3', 'Naruto', null],
  ['3', null, null],
  ['', 'Naruto', null],
  [null, 'Naruto', null],
  ['Naruto', 'Naruto', 'Naruto'],
  ['Something else', 'Naruto', 'Something else'],
  // Never end in nothing, a bare number or only brackets.
  ['QualityLand (dunkle Edition)', 'QualityLand', 'QualityLand (dunkle Edition)'],
  ['QualityLand [Sonderausgabe].', 'QualityLand', 'QualityLand [Sonderausgabe].'],
  ['QualityLand 2.0', 'QualityLand', 'QualityLand 2.0'],
  ['QualityLand – 1 –', 'QualityLand', 'QualityLand – 1 –'],
  ['QualityLand: Band 3', 'QualityLand', 'QualityLand: Band 3'],
  ['QualityLand 2.0: Kikis Geheimnis', 'QualityLand', 'Kikis Geheimnis'],
  ['QualityLand 2.0 - Kikis Geheimnis', 'QualityLand', 'Kikis Geheimnis'],
]

for (const [title, series, expected] of cases) {
  test(`${JSON.stringify(title)} in ${JSON.stringify(series)}`, () => {
    assert.equal(shortVolumeTitle(title, series), expected)
  })
}

test('a remainder equal to the volume number is dropped, otherwise the full title stays', () => {
  assert.equal(shortVolumeTitle('Naruto 3', 'Naruto', 3), null)
  assert.equal(shortVolumeTitle('Naruto Band 3', 'Naruto', 3), null)
  assert.equal(shortVolumeTitle('Naruto 3', 'Naruto', 4), 'Naruto 3')
  assert.equal(shortVolumeTitle('Naruto 3', 'Naruto'), 'Naruto 3')
  assert.equal(shortVolumeTitle('QualityLand 2.0', 'QualityLand', 2), 'QualityLand 2.0')
  assert.equal(shortVolumeTitle('QualityLand (dunkle Edition)', 'QualityLand', 1), 'QualityLand (dunkle Edition)')
})

test('a file-name title falls back to the title providers know for the number', () => {
  assert.equal(volumeDisplayTitle('Asterix - 041', 'Asterix', 'Asterix in Lusitanien', 41), 'In Lusitanien')
  assert.equal(volumeDisplayTitle('Asterix - 041', 'Asterix', null, 41), null)
  assert.equal(volumeDisplayTitle('Asterix und Kleopatra', 'Asterix', 'Asterix in Lusitanien', 2), 'Kleopatra')
})
