import { useQuery } from '@tanstack/react-query'
import { motion, useReducedMotion, type PanInfo } from 'motion/react'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from 'react-router'
import { api, ApiError } from '../../api/client'
import type { DictionaryResult } from '../../api/dictionary'
import { ExternalIcon } from '../../components/icons'
import { IconClose, IconNote } from '../icons'
import { place, PLACE_MARGIN as MARGIN, type Place } from '../marks/place'
import type { WordHit } from './controller'
import { posLabel, tagLabel } from './dictionaryLabels'
import { targetLang, translationsReady, useDictionaries } from './useHints'
import { useBackClose } from '../../components/useBackClose'

const SHOWN = 3
const WIDTH = 380

const LOOKUP_TIMEOUT_MS = 20_000

/** The query's own signal plus a deadline, so that a lookup that never answers ends in an error instead of spinning. */
function withTimeout(signal: AbortSignal, ms: number): AbortSignal {
  if (typeof AbortSignal.any === 'function' && typeof AbortSignal.timeout === 'function') return AbortSignal.any([signal, AbortSignal.timeout(ms)])
  // Older browsers: a manual controller that follows the query's signal.
  const ctl = new AbortController()
  const timer = setTimeout(() => ctl.abort(new DOMException('The lookup timed out', 'TimeoutError')), ms)
  const stop = () => {
    clearTimeout(timer)
    ctl.abort(signal.reason)
  }
  if (signal.aborted) stop()
  else signal.addEventListener('abort', stop, { once: true })
  return ctl.signal
}

/** Two-letter code of the language to look in: the book's, or else the interface language. */
function dictionaryLang(book: string, ui: string) {
  return (book || ui || 'en').toLowerCase().split(/[-_]/)[0]
}

/**
 * The dictionary card of a picked word: a popover anchored to the word, a bottom sheet on phones. It does not take the
 * focus, so the reader's keys keep working; outside taps, Escape and page turns close it (the reader handles those).
 */
export function DictionaryCard({ hit, bookLang, admin, phone, onClose, onNote }: { hit: WordHit; bookLang: string; admin: boolean; phone: boolean; onClose: () => void; onNote: () => void }) {
  const { t, i18n } = useTranslation()
  const reduce = useReducedMotion() ?? false
  const lang = dictionaryLang(bookLang, i18n.language)
  // The translation into the interface language comes along when that differs from the book's language and its dictionary can do it.
  const dicts = useDictionaries()
  const target = targetLang(lang, i18n.language)
  const wantTarget = target && translationsReady(dicts.data, target) ? target : ''
  // The sentence (and where the word is in it) tells which reading of the word is meant.
  const sentence = hit.sentence.slice(0, 500)
  const offset = hit.offset >= 0 && hit.offset < 500 ? hit.offset : -1
  const q = useQuery({
    queryKey: ['dictionary', lang, wantTarget, hit.word.toLowerCase(), sentence, offset],
    enabled: !dicts.isPending,
    queryFn: ({ signal }) => api<DictionaryResult>('GET', `/dictionary/lookup?lang=${encodeURIComponent(lang)}${wantTarget ? `&target=${encodeURIComponent(wantTarget)}` : ''}&word=${encodeURIComponent(hit.word)}&sentence=${encodeURIComponent(sentence)}${offset >= 0 ? `&offset=${offset}` : ''}`, undefined, { signal: withTimeout(signal, LOOKUP_TIMEOUT_MS) }),
    retry: false,
    staleTime: 5 * 60_000,
  })
  useBackClose(true, onClose)
  const [more, setMore] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  const [pos, setPos] = useState<Place | null>(null)

  // A long press opens the card under the finger. The click of letting go is not meant for the button that came to lie there.
  useEffect(() => {
    let pressed = false
    let letGo = -Infinity
    const down = () => { pressed = true }
    const up = () => { if (!pressed) letGo = performance.now() }
    const click = (e: MouseEvent) => {
      if (pressed || performance.now() - letGo > 400 || !box.current?.contains(e.target as Node)) return
      e.preventDefault()
      e.stopPropagation()
    }
    window.addEventListener('pointerdown', down, true)
    window.addEventListener('pointerup', up, true)
    window.addEventListener('click', click, true)
    return () => {
      window.removeEventListener('pointerdown', down, true)
      window.removeEventListener('pointerup', up, true)
      window.removeEventListener('click', click, true)
    }
  }, [])

  // Measure after every change of content so that the card flips and stays on screen.
  useLayoutEffect(() => {
    const el = box.current
    if (!el || phone) return
    const measure = () => setPos(place(hit.rect, el.offsetWidth, el.offsetHeight))
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    return () => ro.disconnect()
  }, [hit, phone, q.status, more])

  const language = new Intl.DisplayNames([i18n.language], { type: 'language' }).of(lang) ?? lang
  const err = q.error instanceof ApiError ? q.error : null
  const missing = err?.code === 'not_installed' || err?.code === 'unsupported_language'
  // Our own deadline aborts the fetch (TimeoutError); the server's deadline answers 504 with the code "timeout".
  const timedOut = q.error instanceof DOMException ? q.error.name === 'TimeoutError' : err?.code === 'timeout' || err?.status === 504
  const res = q.data

  const senses = (res?.entries ?? []).flatMap((e, ei) => e.senses.map((s, si) => ({ s, ei, si })))
  const shown = more ? senses : senses.slice(0, SHOWN)
  const rest = senses.length - shown.length
  const head = res?.entries[0]
  const trans = res?.translations ?? []
  const targetName = wantTarget ? (new Intl.DisplayNames([i18n.language], { type: 'language' }).of(wantTarget) ?? wantTarget) : ''

  const transBlock = (
    <>
      {trans.length > 0 && (
        <section className="bk-dict-trans" aria-label={t('dictionary.card.translation')}>
          <h3 className="bk-dict-pos-h" lang={i18n.language}>
            {t('dictionary.card.translation')} · {targetName}
          </h3>
          {trans.slice(0, 3).map((g, i) => (
            <p key={i} lang={res?.target}>
              {trans.length > 1 && <span className="bk-dict-trans-pos">{posLabel(t, g.pos)}</span>}
              {g.glosses.slice(0, 3).join(' · ')}
            </p>
          ))}
        </section>
      )}
    </>
  )

  const body = (
    <>
      <div className="bk-dict-head">
        <div className="bk-dict-title">
          <span className="bk-dict-word" lang={lang}>
            {res?.found ? res.word : hit.word}
          </span>
          {res?.found && head && <span className="bk-dict-pos">{[...new Set(res.entries.map((e) => posLabel(t, e.pos)))].join(' · ')}</span>}
        </div>
        {/* Notes need no dictionary: the action is there whatever the lookup says. */}
        <button type="button" className="btn mk-note-word" onClick={onNote}>
          <IconNote width={17} height={17} />
          {t('reader.marks.note')}
        </button>
        {!phone && (
          <button type="button" className="btn icon rd-ib bk-dict-x" aria-label={t('dictionary.card.close')} onClick={onClose}>
            <IconClose />
          </button>
        )}
      </div>
      {(q.isPending || dicts.isPending) && (
        <p className="bk-dict-note" role="status">
          <span className="bk-dict-dots" aria-hidden="true" />
          {t('dictionary.card.loading')}
        </p>
      )}
      {missing && (
        <div className="bk-dict-note" role="status">
          <p>{err?.code === 'unsupported_language' ? t('dictionary.card.unsupported', { language }) : t('dictionary.card.notInstalled', { language })}</p>
          {err?.code === 'not_installed' &&
            (admin ? (
              <Link className="btn bk-dict-link" to="/admin/dictionaries">
                {t('dictionary.card.manage')}
              </Link>
            ) : (
              <p className="bk-dict-sub">{t('dictionary.card.askAdmin')}</p>
            ))}
        </div>
      )}
      {q.isError && !missing && (
        <div className="bk-dict-note" role="alert">
          <p>{timedOut ? t('dictionary.card.timeout') : t('dictionary.card.error')}</p>
          <button type="button" className="btn bk-dict-link" onClick={() => void q.refetch()}>
            {t('dictionary.card.retry')}
          </button>
        </div>
      )}
      {res && !res.found && trans.length === 0 && (
        <p className="bk-dict-note" role="status">
          {t('dictionary.card.notFound', { word: hit.word })}
        </p>
      )}
      {res && !res.found && transBlock}
      {res && !res.found && trans.length > 0 && res.translation_attribution && (
        <a className="bk-dict-src" href={res.translation_attribution.url} target="_blank" rel="noopener noreferrer">
          {t('dictionary.card.translationSource', { license: res.translation_attribution.license })}
          <ExternalIcon size={12} />
        </a>
      )}
      {res?.found && (
        <>
          {res.form_of && (
            <p className="bk-dict-form">
              {t('dictionary.card.formOf', { lemma: res.form_of.lemma })}
              {res.form_of.tags && res.form_of.tags.length > 0 && <span className="bk-dict-tags"> · {res.form_of.tags.slice(0, 4).map((x) => tagLabel(t, x)).join(', ')}</span>}
            </p>
          )}
          {res.compound && (
            <p className="bk-dict-form">{t('dictionary.card.compound', { parts: res.compound.parts.join(' + ') })}</p>
          )}
          <div className="bk-dict-senses">
            {res.entries.map((e, ei) => {
              const mine = shown.filter((x) => x.ei === ei)
              if (mine.length === 0) return null
              return (
                <section key={ei} className={e.other ? 'bk-dict-other' : undefined}>
                  {res.entries.length > 1 && (
                    <h3 className="bk-dict-pos-h">
                      {posLabel(t, e.pos)}
                      {e.other && <span lang={lang}> · {e.word}</span>}
                    </h3>
                  )}
                  <ol start={1}>
                    {mine.map(({ s, si }) => (
                      <li key={si}>
                        <span className="bk-dict-gloss">
                          {s.tags && s.tags.filter((x) => x !== 'form-of').length > 0 && <span className="bk-dict-tag">{s.tags.filter((x) => x !== 'form-of').slice(0, 2).map((x) => tagLabel(t, x)).join(', ')} </span>}
                          {s.gloss}
                        </span>
                        {s.example && <span className="bk-dict-ex">{s.example}</span>}
                      </li>
                    ))}
                  </ol>
                </section>
              )
            })}
          </div>
          {(rest > 0 || more) && senses.length > SHOWN && (
            <button type="button" className="bk-dict-more" aria-expanded={more} onClick={() => setMore((m) => !m)}>
              {more ? t('dictionary.card.fewer') : t('dictionary.card.more', { count: rest })}
            </button>
          )}
          {transBlock}
          {res.attribution && (
            <a className="bk-dict-src" href={res.attribution.url} target="_blank" rel="noopener noreferrer">
              {t('dictionary.card.source', { license: res.attribution.license })}
              <ExternalIcon size={12} />
            </a>
          )}
          {trans.length > 0 && res.translation_attribution && (
            <a className="bk-dict-src bk-dict-src-2" href={res.translation_attribution.url} target="_blank" rel="noopener noreferrer">
              {t('dictionary.card.translationSource', { license: res.translation_attribution.license })}
              <ExternalIcon size={12} />
            </a>
          )}
        </>
      )}
    </>
  )

  if (phone) {
    const end = (_: unknown, info: PanInfo) => {
      if (info.offset.y > 70 || info.velocity.y > 500) onClose()
    }
    return (
      <motion.div
        ref={box}
        className="bk-dict bk-dict-sheet"
        role="dialog"
        aria-label={t('dictionary.card.label')}
        initial={reduce ? { opacity: 0 } : { y: '100%' }}
        animate={reduce ? { opacity: 1 } : { y: 0 }}
        exit={reduce ? { opacity: 0 } : { y: '100%' }}
        transition={reduce ? { duration: 0.12 } : { type: 'spring', stiffness: 420, damping: 38, mass: 0.9 }}
        drag={reduce ? false : 'y'}
        dragConstraints={{ top: 0, bottom: 0 }}
        dragElastic={{ top: 0, bottom: 0.5 }}
        onDragEnd={end}
      >
        <button type="button" className="bk-dict-grab" aria-label={t('dictionary.card.close')} onClick={onClose} />
        {body}
      </motion.div>
    )
  }
  const dy = pos?.above === false ? -6 : 6
  return (
    <motion.div
      ref={box}
      className="bk-dict bk-dict-pop"
      role="dialog"
      aria-label={t('dictionary.card.label')}
      data-above={pos?.above}
      style={{ left: pos?.left ?? 0, top: pos?.top ?? 0, width: Math.min(WIDTH, window.innerWidth - 2 * MARGIN), transformOrigin: pos?.origin, visibility: pos ? 'visible' : 'hidden' }}
      initial={reduce ? { opacity: 0 } : { opacity: 0, y: dy, scale: 0.97 }}
      animate={reduce ? { opacity: 1 } : { opacity: 1, y: 0, scale: 1 }}
      exit={reduce ? { opacity: 0 } : { opacity: 0, y: dy / 2, scale: 0.98 }}
      transition={reduce ? { duration: 0.12 } : { type: 'spring', stiffness: 520, damping: 34, mass: 0.7 }}
    >
      {body}
    </motion.div>
  )
}
