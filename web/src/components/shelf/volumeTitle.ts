/** Letters and digits of a character, lower case and without accents; "" for punctuation and spaces. */
function fold(ch: string): string {
  return ch.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]/gu, '')
}

/** Length of the leading part of `title` that spells `series` (case, accents, punctuation and spaces ignored), or 0.
 * The match must end at a word boundary, so "Narutoshippuden" does not start with "Naruto". */
function seriesPrefixEnd(title: string, series: string): number {
  const want = Array.from(series).map(fold).join('')
  if (!want) return 0
  let got = ''
  let i = 0
  const chars = Array.from(title)
  for (; i < chars.length && got.length < want.length; i++) {
    got += fold(chars[i])
    if (!want.startsWith(got)) return 0
  }
  if (got !== want) return 0
  if (i < chars.length && /[\p{L}\p{N}]/u.test(chars[i])) return 0
  return chars.slice(0, i).join('').length
}

/** "3", "Band 3", "Bd. 3", "Vol. 3", "Volume 3", "Tome 3", "#3", "Teil 3": a volume label, not a title. */
const GENERIC = /^(?:(?:band|bd|vol|volume|tome|teil|book|buch|part|no|nr|issue)\.?\s*)?#?\s*\d+(?:[.,]\d+)?$/i
const SEPARATORS = /^[\s:\-–—,./]+/
const CONNECTOR = /^(?:and\s+the|und|and|&)(?=[\s\p{P}]|$)/iu

/** The title of a volume as shown under its number: the series name and the connector after it are dropped
 * ("Harry Potter und der Stein der Weisen" becomes "Der Stein der Weisen"). A title equal to the series title is shown in full.
 * null when the title is empty or only a volume label such as "Band 3". */
export function shortVolumeTitle(title: string | null | undefined, seriesTitle?: string | null): string | null {
  const full = (title ?? '').trim()
  if (!full) return null
  let rest = full
  const end = seriesTitle ? seriesPrefixEnd(rest, seriesTitle) : 0
  if (end > 0) {
    rest = rest.slice(end).replace(SEPARATORS, '').replace(CONNECTOR, '').replace(SEPARATORS, '').trim()
    if (rest) rest = rest.charAt(0).toUpperCase() + rest.slice(1)
  }
  // A volume named like its series keeps its full title, so every volume shows its name.
  if (!rest) return GENERIC.test(full) ? null : full
  if (GENERIC.test(rest)) return null
  return rest
}

/** The title to show for a volume: its own, shortened (see shortVolumeTitle) or, where that is empty or only a volume
 * label such as "Asterix - 041", the title a provider knows for its number, shortened the same way. null if neither. */
export function volumeDisplayTitle(title: string | null | undefined, seriesTitle: string | null | undefined, known: string | null | undefined): string | null {
  return shortVolumeTitle(title, seriesTitle) ?? shortVolumeTitle(known, seriesTitle)
}
