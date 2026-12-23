import type { TFunction } from 'i18next'
import { ApiError } from '../../api/client'
import { errorText } from '../../lib/errors'
import { relativeTimeByUnit } from '../../lib/relativeTime'
import type { RequestItem } from '../../api/requests'

/** The text under the status chip for what the worker wrote as status detail (English, stable text of the server). */
export function detailText(t: TFunction, r: RequestItem, lang: string): string {
  const d = r.status_detail
  const known: [string, string][] = [
    ['no suitable release', 'noRelease'],
    ['Prowlarr is not configured', 'noProwlarr'],
    ['Prowlarr is not reachable', 'prowlarrDown'],
    ['no download client set up for', 'noClient'],
    ['the download client was removed', 'clientRemoved'],
    ['the download is gone from the client', 'itemGone'],
    ['the download client reports an error', 'clientError'],
    ['the download client does not list the download', 'notListed'],
    ['the download client did not accept the release', 'grabFailed'],
  ]
  let text = ''
  const imp = importDetail(t, d)
  if (imp) text = imp
  else if (d.endsWith('download client is not reachable')) text = t('req.detail.clientDown')
  else {
    const hit = known.find(([p]) => d.startsWith(p))
    if (hit) text = t(`req.detail.${hit[1]}`)
  }
  if (!text) {
    text = d || (r.status === 'pending' && r.requested_by && !r.mine ? t('req.detail.pendingFor', { name: r.requested_by }) : t(`req.detail.${r.status}`))
  }
  if (r.status === 'searching' && r.next_search_at) text += ' ' + t('req.detail.next', { when: relativeTimeByUnit(r.next_search_at, lang) })
  return text
}

/** The details the importer writes (English, with the folder or library in them) in the user's language. */
function importDetail(t: TFunction, d: string): string {
  if (d === 'imported') return t('req.detail.importedPlain')
  if (d === 'already in library') return t('req.detail.alreadyIn')
  if (d === 'import failed') return t('req.detail.importFailed')
  if (d.startsWith('import postponed')) return t('req.detail.importRetry')
  if (d.startsWith('Imported into ')) return t('req.detail.imported', { library: d.slice('Imported into '.length) })
  const rules: [RegExp, string, (m: RegExpMatchArray) => Record<string, string>][] = [
    [/^No library to import into for (\w+)/, 'noImportLibrary', (m) => ({ type: t(`req.kind.${m[1]}`, { defaultValue: m[1] }) })],
    [/^The downloaded files are not at (.+?)\. /, 'importMissing', (m) => ({ path: m[1] })],
    [/^Permission denied reading (.+?)\. /, 'importDenied', (m) => ({ path: m[1] })],
    [/^Permission denied writing into (.+?)\. /, 'importDeniedWrite', (m) => ({ path: m[1] })],
    [/^No importable file found in (.+?) \(/, 'importNoFile', (m) => ({ path: m[1] })],
    [/^No file for volume (\S+) in the download/, 'importNoVolume', (m) => ({ volume: m[1] })],
  ]
  for (const [re, key, args] of rules) {
    const m = d.match(re)
    if (m) return t(`req.detail.${key}`, args(m))
  }
  return ''
}

/** An API error with a message in the user's language where the server gave a code. */
export function requestErrorText(t: TFunction, err: unknown): string {
  if (err instanceof ApiError && err.code && ['not_configured', 'no_client', 'bad_release', 'unknown_release', 'no_download', 'unreachable', 'unauthorized', 'not_found', 'bad_response', 'failed'].includes(err.code)) {
    return t(`req.error.${err.code}`)
  }
  return errorText(t, err)
}
