// Which section of an EPUB is page 2 and may be a second cover. No imports, so that node can test it.

export type SecondCover = {
  /** Index in the reading order. */
  index: number
  /** Section id, as the server expects it. */
  doc: string
  /** Its picture. */
  src: string
  /** The picture of page 1, if it has a single one. */
  keepSrc: string | null
}

type Page = { id: string; linear?: string; createDocument?: () => Promise<Document>; resolveHref?: (href: string) => string }

type Options = {
  coverIndex: number | undefined
  /** Id of the cover page the reader adds itself: it is not part of the file. */
  coverId: string
  coverHref: string | undefined
  /** `pictureOf` of open.ts. */
  picture: (doc: Document, resolve: (src: string) => string, coverHref?: string) => { hrefs: string[] } | null
}

/**
 * The second section actually shown, when it is a page with exactly one picture and page 1 is a
 * picture page too. Never the first section of the file (that is the case behind an added cover page).
 */
export async function findSecondCover(sections: Page[], o: Options): Promise<SecondCover | undefined> {
  const [a, b] = sections.flatMap((s, i) => (s.linear !== 'no' || i === o.coverIndex ? [i] : []))
  if (b === undefined || b === 0 || sections[a].id === o.coverId) return undefined
  const read = async (s: Page, coverHref?: string) => {
    if (!s.createDocument) return null
    return o.picture(await s.createDocument(), (src) => s.resolveHref?.(src) ?? src, coverHref)
  }
  try {
    const first = await read(sections[a], o.coverHref)
    const second = first && (await read(sections[b]))
    if (!first || second?.hrefs.length !== 1) return undefined
    return { index: b, doc: sections[b].id, src: second.hrefs[0], keepSrc: first.hrefs.length === 1 ? first.hrefs[0] : null }
  } catch {
    return undefined // unreadable section
  }
}
