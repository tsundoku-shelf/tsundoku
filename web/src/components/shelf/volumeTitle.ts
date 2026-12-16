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

/** A number or version followed by a separator and a real title: "2.0: Kikis Geheimnis" -> "Kikis Geheimnis". */
const NUMBER_LEAD = /^\d+(?:[.,]\d+)*\s*[:\-–—]\s*(?=\p{L})/u
/** Only a bracketed part, possibly with trailing punctuation: "(dunkle Edition)", "[Sonderausgabe]". */
const BRACKET_ONLY = /^[([{][^)\]}]*[)\]}][\s\p{P}]*$/u

/** The title of a volume as shown under its number: the series name and the connector after it are dropped
 * ("Harry Potter und der Stein der Weisen" becomes "Der Stein der Weisen").
 * If the remainder starts with a number/version and a separator before a real title, only that title is kept
 * ("QualityLand 2.0: Kikis Geheimnis" becomes "Kikis Geheimnis").
 * The full title is shown instead whenever the remainder would be empty, a bare volume label or number ("2.0", "Band 3"),
 * only a bracketed part ("(dunkle Edition)") or free of letters, so a volume never ends up without a name.
 * A remainder that is only the volume's own number or label ("Naruto 3" for volume 3) is redundant under the number and gives null;
 * a different number or a version like "2.0" (for volume 2) keeps the full title.
 * null when the full title is empty or itself only a volume label such as "Band 3". */
export function shortVolumeTitle(title: string | null | undefined, seriesTitle?: string | null, volumeNumber?: number | null): string | null {
  const full = (title ?? '').trim()
  if (!full) return null
  if (GENERIC.test(full)) return null
  let rest = full
  const end = seriesTitle ? seriesPrefixEnd(rest, seriesTitle) : 0
  if (end > 0) {
    rest = rest.slice(end).replace(SEPARATORS, '').replace(CONNECTOR, '').replace(SEPARATORS, '').trim()
    rest = rest.replace(NUMBER_LEAD, '')
    if (rest) rest = rest.charAt(0).toUpperCase() + rest.slice(1)
  }
  if (rest && volumeNumber != null && GENERIC.test(rest) && !/[.,]0+$/.test(rest)) {
    const n = /\d+(?:[.,]\d+)?$/.exec(rest)
    if (n && Number(n[0].replace(',', '.')) === volumeNumber) return null
  }
  if (!rest || GENERIC.test(rest) || BRACKET_ONLY.test(rest) || !/\p{L}/u.test(rest)) return full
  return rest
}

/** The title to show for a volume: its own, shortened (see shortVolumeTitle) or, where that is empty or only a volume
 * label such as "Asterix - 041", the title a provider knows for its number, shortened the same way. null if neither. */
export function volumeDisplayTitle(title: string | null | undefined, seriesTitle: string | null | undefined, known: string | null | undefined, volumeNumber?: number | null): string | null {
  return shortVolumeTitle(title, seriesTitle, volumeNumber) ?? shortVolumeTitle(known, seriesTitle, volumeNumber)
}
