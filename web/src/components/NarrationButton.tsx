import { useQuery } from '@tanstack/react-query'
import type { TFunction } from 'i18next'
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import type { Book } from '../api/books'
import { ApiError, apiBlob } from '../api/client'
import { isActive, useNarration, useNarrationActions, useNarrationVoices, type Narration } from '../api/narration'
import { formatSize } from '../api/requests'
import { atLeast, useAuth } from '../auth'
import { errorText } from '../lib/errors'
import { removeOfflineNarration, useOffline } from '../offline/store'
import { SERVER_VOICE } from '../reader/book/speech/backend'
import type { BookSentence } from '../reader/book/speech/bookSentences'
import { readBookSentences } from '../reader/book/speech/readBook'
import { loadPrefs } from '../reader/book/speech/prefs'
import { silence, sleep } from '../reader/book/speech/server'
import { IconPause, IconPlay } from '../reader/icons'
import { engineFor } from '../reader/settings'
import { ConfirmButton } from './ConfirmButton'
import { CheckIcon, HeadphonesIcon, TrashIcon } from './icons'
import { estimateNarration, formatDuration, percentOf, sampleSentence } from './narration'
import { Select } from './Select'
import { Sheet } from './Sheet'
import './offline.css'

const failure = (t: TFunction, e: unknown) => {
  const code = e instanceof ApiError ? e.code : undefined
  return code === 'speech_off' ? t('narration.speechOff') : code === 'speech_unavailable' ? t('narration.speechUnavailable') : errorText(t, e)
}

/**
 * Narrate a book ahead of time: starts it, shows the progress and, when done, that the book is narrated.
 * Nothing for readers while there is no narration, on the server or on this device.
 */
export function NarrationButton({ book, menu = false }: { book: Book; menu?: boolean }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const epub = engineFor(book.format) === 'epub'
  const data = useNarration(book.id, epub).data
  const saved = useOffline().books?.find((b) => b.bookId === book.id)?.narration
  const n = data?.narration
  const canManage = !!data?.can_manage
  if (!epub || (!n && !canManage && !saved)) return null
  // Only on this device: still said to be narrated, so that the audio can be removed.
  const kept = !n && !canManage
  const percent = n ? percentOf(n) : 0
  const [label, short] = kept
    ? [t('narration.done'), t('narration.done')]
    : !n
    ? [t('narration.button'), t('narration.button')]
    : isActive(n)
      ? [t('narration.running', { percent }), `${percent} %`]
      : n.status === 'done'
        ? [t('narration.done'), t('narration.done')]
        : [t('narration.stoppedAt', { percent }), t('narration.stoppedShort', { percent })]
  return (
    <>
      <button type="button" {...(menu ? { role: 'menuitem' } : {})} className={`${menu ? 'menuitem' : 'btn'}${isActive(n) ? ' offline-run' : ''}`} aria-label={label} onClick={() => setOpen(true)}>
        {isActive(n) && <span className="offline-fill" style={{ width: `${percent}%` }} aria-hidden="true" />}
        <span className="offline-run-text">
          {kept || n?.status === 'done' ? <CheckIcon /> : <HeadphonesIcon />}
          {menu ? label : <><span className="lbl-long">{label}</span><span className="lbl-short">{short}</span></>}
        </span>
      </button>
      <Sheet open={open} title={t('narration.title')} subtitle={book.title} onClose={() => setOpen(false)} className="narration-sheet">
        {saved && (
          <Device
            bytes={saved.bytes}
            onRemove={() => {
              // Nothing is left to show then.
              if (kept) setOpen(false)
              void removeOfflineNarration(book.id)
            }}
          />
        )}
        {n ? <Existing book={book} canStart={canManage} n={n} onClose={() => setOpen(false)} /> : canManage && <Create book={book} />}
      </Sheet>
    </>
  )
}

/** The audio saved on this device. */
function Device({ bytes, onRemove }: { bytes: number; onRemove: () => void }) {
  const { t, i18n } = useTranslation()
  return (
    <div className="narration-device">
      <span>{t('offline.narration.onDevice', { size: formatSize(bytes, i18n.language) })}</span>
      <button type="button" className="btn sm" aria-label={t('offline.narration.remove')} onClick={onRemove}>
        <TrashIcon />
        {t('offline.narration.removeShort')}
      </button>
    </div>
  )
}

/** How often a busy server is asked for the sample. */
const PREVIEW_TRIES = 4

async function sampleAudio(bookId: number, voice: string, { text, lang }: BookSentence, signal: AbortSignal) {
  for (let tries = 1; ; tries++) {
    try {
      return await apiBlob(`/books/${bookId}/speech`, { text, voice, lang: lang.split(/[-_]/)[0] }, signal)
    } catch (e) {
      const { status, retryAfter } = e as { status?: number; retryAfter?: number }
      if ((status !== 429 && status !== 503) || tries >= PREVIEW_TRIES) throw e
      await sleep(Math.min(retryAfter || 2, 5) * 1000, signal)
    }
  }
}

/** A sentence of the book in the chosen voice; stopped by another voice and on unmount. */
function usePreview(bookId: number, voice: string, sample: BookSentence | undefined) {
  const [state, setState] = useState<'idle' | 'loading' | 'playing'>('idle')
  const [error, setError] = useState<unknown>(null)
  const end = useRef(() => {})
  const stop = useCallback(() => {
    end.current()
    end.current = () => {}
    setState('idle')
  }, [])
  useEffect(() => stop, [voice, stop])

  const play = () => {
    if (!sample) return
    stop()
    setError(null)
    setState('loading')
    const abort = new AbortController()
    const audio = new Audio()
    let url = URL.createObjectURL(silence())
    end.current = () => {
      abort.abort()
      audio.onended = audio.onerror = audio.onpause = null
      audio.pause()
      URL.revokeObjectURL(url)
    }
    const fail = (e: unknown) => {
      if (abort.signal.aborted) return
      setError(e)
      stop()
    }
    const unplayable = () => fail(new ApiError(503, 'playback', 'speech_unavailable'))
    // Mobile browsers only let an element play that once played within a click.
    audio.src = url
    void audio.play().catch(() => {})
    sampleAudio(bookId, voice, sample, abort.signal).then((blob) => {
      if (abort.signal.aborted) return
      URL.revokeObjectURL(url)
      url = URL.createObjectURL(blob)
      audio.src = url
      audio.onended = audio.onpause = stop
      audio.onerror = unplayable
      audio.play().then(() => {
        if (!abort.signal.aborted) setState('playing')
      }, unplayable)
    }, fail)
  }
  return { state, error, play, stop }
}

/** No narration yet: the voice, what it will take, start. */
function Create({ book }: { book: Book }) {
  const { t, i18n } = useTranslation()
  const lang = book.language || navigator.language
  const voices = useNarrationVoices(lang, true)
  // Reading the file is given up when the sheet closes.
  const text = useQuery({
    queryKey: ['book-sentences', book.id],
    queryFn: ({ signal }) => readBookSentences(book.id, signal),
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  })
  const { start } = useNarrationActions(book.id)
  const [chosen, setChosen] = useState('')
  const list = voices.data?.voices ?? []
  const preferred = loadPrefs().voices[lang.slice(0, 2).toLowerCase()]?.replace(SERVER_VOICE, '')
  const voice = chosen || (list.some((v) => v.id === preferred) ? preferred! : (list[0]?.id ?? ''))
  const sample = text.data && sampleSentence(text.data)
  const preview = usePreview(book.id, voice, sample)
  const previewLabel = t(preview.state === 'idle' ? 'narration.preview' : 'narration.previewStop')
  const estimate = text.data && estimateNarration(text.data.sentences.reduce((sum, s) => sum + s.text.length, 0))
  return (
    <>
      <p className="muted">{t('narration.intro')}</p>
      {voices.isSuccess && list.length === 0 ? (
        <p className="error small" role="alert">{t(voices.data.available ? 'narration.noVoice' : 'narration.speechUnavailable')}</p>
      ) : (
        <div className="narration-field">
          <span className="small muted">{t('narration.voice')}</span>
          <div className="narration-voice">
            <Select size="form" aria-label={t('narration.voice')} value={voice} onChange={setChosen} disabled={!voice} options={list.map((v) => ({ value: v.id, label: v.name }))} />
            <button
              type="button"
              className="btn icon"
              aria-label={previewLabel}
              title={previewLabel}
              aria-busy={preview.state === 'loading'}
              disabled={!voice || !sample}
              onClick={preview.state === 'idle' ? preview.play : preview.stop}
            >
              {preview.state === 'loading' ? <span className="narration-wait" /> : preview.state === 'playing' ? <IconPause /> : <IconPlay />}
            </button>
          </div>
        </div>
      )}
      {preview.error !== null && <p className="error small" role="alert">{failure(t, preview.error)}</p>}
      {voices.isError && <p className="error small" role="alert">{failure(t, voices.error)}</p>}
      <div role="status">
        {text.isPending && <p className="muted small">{t('narration.reading')}</p>}
        {estimate && text.data!.sentences.length > 0 && (
          <p>{t('narration.estimate', { time: formatDuration(estimate.seconds, i18n.language), size: formatSize(estimate.bytes, i18n.language) })}</p>
        )}
      </div>
      {(text.isError || text.data?.sentences.length === 0) && <p className="error small" role="alert">{t('narration.unreadable')}</p>}
      <p className="muted small">{t('narration.slow')}</p>
      {start.isError && <p className="error small" role="alert">{failure(t, start.error)}</p>}
      <div className="sheet-foot-slot">
        <button
          type="button"
          className="btn primary"
          disabled={!voice || !text.data?.sentences.length || start.isPending}
          onClick={() => {
            preview.stop()
            start.mutate({ voice, lang: text.data!.lang, sentences: text.data!.sentences })
          }}
        >
          {t('narration.start')}
        </button>
      </div>
    </>
  )
}

function Existing({ book, canStart, n, onClose }: { book: Book; canStart: boolean; n: Narration; onClose: () => void }) {
  const { t, i18n } = useTranslation()
  const lang = i18n.language
  // Stopping and deleting need the role only; starting needs the voice service too.
  const librarian = atLeast(useAuth().data?.user?.role, 'librarian')
  const { start, stop, remove } = useNarrationActions(book.id)
  const [reading, setReading] = useState(false)
  const [readFailed, setReadFailed] = useState(false)
  const abort = useRef<AbortController | null>(null)
  useEffect(() => () => abort.current?.abort(), [])
  const percent = percentOf(n)
  const active = isActive(n)

  const resume = async () => {
    abort.current = new AbortController()
    const { signal } = abort.current
    setReading(true)
    setReadFailed(false)
    try {
      const text = await readBookSentences(book.id, signal)
      start.mutate({ voice: n.voice, lang: text.lang, sentences: text.sentences })
    } catch {
      if (!signal.aborted) setReadFailed(true)
    }
    setReading(false)
  }
  const error = start.error ?? stop.error ?? remove.error

  return (
    <>
      <p>{t('narration.voiceName', { name: n.voice_name })}</p>
      {n.status !== 'done' && (
        <>
          <p>{active ? t('narration.running', { percent }) : t('narration.stoppedAt', { percent })}</p>
          <span className="bar narration-bar" role="progressbar" aria-label={t('narration.title')} aria-valuemin={0} aria-valuemax={100} aria-valuenow={percent}>
            <span style={{ width: `${percent}%` }} />
          </span>
          <p className="muted small">{t('narration.sentences', { done: n.done, total: n.total })}</p>
          {active && n.eta_seconds !== null && <p className="muted small">{t('narration.eta', { time: formatDuration(n.eta_seconds, lang) })}</p>}
        </>
      )}
      <p className="muted small">{t(n.status === 'done' ? 'narration.size' : 'narration.sizeSoFar', { size: formatSize(n.bytes, lang) })}</p>
      {n.status === 'done' && <p className="muted small">{t('narration.doneNote')}</p>}
      {active && n.waiting && <p className="small" role="status">{t(`narration.waiting.${n.waiting}`)}</p>}
      {n.status === 'failed' && n.error && <p className="error small" role="alert">{t(`narration.error.${n.error}`)}</p>}
      {error && <p className="error small" role="alert">{failure(t, error)}</p>}
      {readFailed && <p className="error small" role="alert">{t('narration.unreadable')}</p>}
      {librarian && (
        <div className="sheet-foot-slot">
          {active ? (
            <button type="button" className="btn" disabled={stop.isPending} onClick={() => stop.mutate()}>
              {t('narration.stop')}
            </button>
          ) : (
            <>
              <ConfirmButton
                label={t('narration.delete')}
                question={t('narration.deleteAsk')}
                disabled={remove.isPending}
                onConfirm={() => remove.mutate(undefined, { onSuccess: onClose })}
              />
              {n.status !== 'done' && canStart && (
                <button type="button" className="btn primary" disabled={reading || start.isPending} onClick={() => void resume()}>
                  {reading ? t('narration.reading') : t('narration.continue')}
                </button>
              )}
            </>
          )}
        </div>
      )}
    </>
  )
}
