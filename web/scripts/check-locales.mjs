// Checks the UI translations. Run with `npm run check:i18n`; exits 1 and lists every problem found.
//  - every locale has the same keys as en.json (plural groups compared by base key, `_other` required)
//  - {{variables}} match en.json for each key
//  - no value is empty
//  - static keys used in src/ exist in en.json
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { dirname, extname, join, relative } from 'node:path'
import { fileURLToPath } from 'node:url'

const root = join(dirname(fileURLToPath(import.meta.url)), '..')
const localesDir = join(root, 'src', 'locales')
const srcDir = join(root, 'src')
const PLURALS = ['zero', 'one', 'two', 'few', 'many', 'other']
const SUFFIX = new RegExp(`^(.*)_(${PLURALS.join('|')})$`)
const problems = []

function flatten(obj, prefix = '', out = {}) {
  for (const [k, v] of Object.entries(obj)) {
    const key = prefix ? `${prefix}.${k}` : k
    if (v && typeof v === 'object') flatten(v, key, out)
    else out[key] = v
  }
  return out
}

/** Groups flat keys: plural forms share their base key. Returns Map(base -> { plural, forms: Map(key -> value) }). */
function group(flat) {
  const groups = new Map()
  for (const [key, value] of Object.entries(flat)) {
    const m = SUFFIX.exec(key)
    const base = m ? m[1] : key
    const g = groups.get(base) ?? { plural: false, forms: new Map() }
    if (m) g.plural = true
    g.forms.set(key, value)
    groups.set(base, g)
  }
  return groups
}

const vars = (s) => [...new Set([...String(s).matchAll(/\{\{\s*([^}\s,]+)[^}]*\}\}/g)].map((m) => m[1]))].sort()

const files = readdirSync(localesDir).filter((f) => f.endsWith('.json'))
const flats = {}
for (const f of files) {
  try {
    flats[f] = flatten(JSON.parse(readFileSync(join(localesDir, f), 'utf8')))
  } catch (e) {
    problems.push(`${f}: cannot parse (${e.message})`)
  }
}
const en = flats['en.json']
if (!en) {
  problems.push('en.json is missing or invalid')
} else {
  const enGroups = group(en)
  for (const [f, flat] of Object.entries(flats)) {
    for (const [key, value] of Object.entries(flat)) {
      if (typeof value !== 'string') problems.push(`${f}: ${key} is not a string`)
      else if (value.trim() === '') problems.push(`${f}: ${key} is empty`)
    }
    if (f === 'en.json') continue
    const groups = group(flat)
    for (const [base, eg] of enGroups) {
      const g = groups.get(base)
      if (!g) {
        problems.push(`${f}: missing key ${base}${eg.plural ? ' (plural)' : ''}`)
        continue
      }
      if (eg.plural !== g.plural) {
        problems.push(`${f}: ${base} is ${g.plural ? 'plural' : 'not plural'} but en.json is ${eg.plural ? 'plural' : 'not plural'}`)
        continue
      }
      if (g.plural) {
        if (!g.forms.has(`${base}_other`)) problems.push(`${f}: ${base} needs a _other form`)
        // Plural forms may differ between languages, so compare the variables of all forms together.
        const a = vars([...eg.forms.values()].join(' ')).join(',')
        const b = vars([...g.forms.values()].join(' ')).join(',')
        if (a !== b) problems.push(`${f}: ${base} uses {{${b.split(',').join('}}, {{')}}} but en.json uses {{${a.split(',').join('}}, {{')}}}`)
      } else {
        const a = vars(eg.forms.get(base)).join(',')
        const b = vars(g.forms.get(base)).join(',')
        if (a !== b) problems.push(`${f}: ${base} variables differ: [${b}] vs en.json [${a}]`)
      }
    }
    for (const base of groups.keys()) if (!enGroups.has(base)) problems.push(`${f}: extra key ${base} (not in en.json)`)
  }

  // Keys used in the source.
  const enHas = (key) => enGroups.has(key) || en[key] !== undefined
  const enHasPrefix = (key) => Object.keys(en).some((k) => k.startsWith(`${key}.`))
  const walk = (dir) =>
    readdirSync(dir).flatMap((n) => {
      const p = join(dir, n)
      if (statSync(p).isDirectory()) return n === 'locales' ? [] : walk(p)
      return ['.ts', '.tsx'].includes(extname(p)) && !/\.d\.ts$/.test(p) ? [p] : []
    })
  const patterns = [
    /\bt\(\s*(['"])([A-Za-z0-9_.:-]+)\1/g, // t('a.b'), t("a.b")
    /\bi18nKey=(?:\{\s*)?(['"])([A-Za-z0-9_.:-]+)\1/g, // i18nKey="a.b"
    /\b\w*[kK]ey\s*:\s*(['"])([a-z][A-Za-z0-9_-]*(?:\.[A-Za-z0-9_-]+)+)\1/g, // labelKey: 'a.b'
  ]
  for (const file of walk(srcDir)) {
    const text = readFileSync(file, 'utf8')
    for (const re of patterns) {
      for (const m of text.matchAll(re)) {
        const key = m[2].replace(/^translation:/, '')
        if (!enHas(key) && !enHasPrefix(key)) {
          const line = text.slice(0, m.index).split('\n').length
          problems.push(`${relative(root, file)}:${line}: key "${key}" is not in en.json`)
        }
      }
    }
  }
}

if (problems.length) {
  console.error(`i18n check failed with ${problems.length} problem(s):\n`)
  for (const p of problems) console.error(`  - ${p}`)
  process.exit(1)
}
console.log(`i18n check passed (${files.length} locales, ${Object.keys(en).length} keys in en.json).`)
