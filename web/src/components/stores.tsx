import type { TFunction } from 'i18next'
import type { SettingField } from '../api/metadata'
import { Flag } from './flags'
import type { SelectOption } from './Select'

/** Country of an Amazon domain ("amazon.co.uk" -> GB). */
const AMAZON_COUNTRY: Record<string, string> = {
  'amazon.com': 'US',
  'amazon.de': 'DE',
  'amazon.co.uk': 'GB',
  'amazon.fr': 'FR',
  'amazon.it': 'IT',
  'amazon.es': 'ES',
  'amazon.co.jp': 'JP',
  'amazon.ca': 'CA',
  'amazon.com.au': 'AU',
}

function regionName(lang: string, code: string): string | undefined {
  try {
    return new Intl.DisplayNames([lang], { type: 'region' }).of(code.toUpperCase())
  } catch {
    return undefined
  }
}

function languageName(lang: string, code: string): string | undefined {
  try {
    return new Intl.DisplayNames([lang], { type: 'language' }).of(code)
  } catch {
    return undefined
  }
}

/**
 * Select options of a provider setting. The stored values stay as the provider declares them; stores get a
 * flag and a readable name in the UI language ("de/de" -> Deutschland · Deutsch), the raw code as a hint.
 */
export function settingOptions(f: SettingField, lang: string, t: TFunction): SelectOption[] {
  return f.options.map((o) => {
    const fallback = o.label || (o.value === '' ? t('metadata.setting.default') : o.value)
    if (f.name === 'store') {
      // Kobo: "country/language"
      const [cc, ll] = o.value.split('/')
      const country = cc && regionName(lang, cc)
      if (country) {
        const l = ll && languageName(lang, ll)
        return { value: o.value, label: l ? `${country} · ${l}` : country, hint: o.value, icon: <Flag country={cc} /> }
      }
    } else if (f.name === 'domain') {
      const cc = AMAZON_COUNTRY[o.value]
      const country = cc && regionName(lang, cc)
      if (cc && country) return { value: o.value, label: `${country} (${o.value})`, icon: <Flag country={cc} /> }
    }
    return { value: o.value, label: fallback }
  })
}
