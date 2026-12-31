// Which language a block of text is spoken in. Books often carry the lang attribute of a template
// (lang="en" on the headings of a German book), so another language than the book's needs evidence.

/** Frequent function words; only the languages listed here can be told apart. */
const WORDS: Record<string, Set<string>> = Object.fromEntries(
  Object.entries({
    de: 'der die das und ist nicht ich du er sie es wir ein eine einen einem den dem des zu mit auf für von im auch als aber wie noch nur schon war hatte sich mich dich ihr sein',
    en: 'the and is not you he she it we they a an of to with on for from in at as but how was were had have this that there his her my your be been are what',
    fr: 'le la les un une des et est ne pas je tu il elle nous vous ils de du à au en que qui dans pour sur avec mais ce cette son sa ses était avait plus',
    es: 'el la los las un una unos y es no yo tú él ella nosotros de del a al en que quien por para con pero este esta su sus era había más como muy lo se',
    it: 'il lo la i gli le un uno una e è non io tu lui lei noi di del della a al in che chi per con ma questo questa suo sua era aveva più come sono si',
    pt: 'o a os as um uma e é não eu tu ele ela nós de do da em no na que quem por para com mas este esta seu sua era havia mais como muito se você',
    nl: 'de het een en is niet ik je jij hij zij ze wij we van te op voor met aan in bij ook als maar hoe nog al was had zich mijn zijn haar dat dit er',
  }).map(([lang, words]) => [lang, new Set(words.split(' '))]),
)

const primary = (lang: string) => lang.split(/[-_]/)[0].toLowerCase()

/**
 * The language of a block: that declared for it, unless it differs from the book's and the block's
 * words do not bear it out. `known` is false when `book` is only a guess (the book names no language).
 */
export function blockLanguage(declared: string, book: string, text: string, known = true): string {
  if (!declared) return book
  const theirs = WORDS[primary(declared)]
  const ours = WORDS[primary(book)]
  if (!known || primary(declared) === primary(book) || !theirs || !ours) return declared
  const words = text.replace(/\u00ad/g, '').toLowerCase().match(/\p{L}+/gu) ?? []
  const count = (list: Set<string>) => words.filter((w) => list.has(w)).length
  return count(theirs) > count(ours) ? declared : book
}
