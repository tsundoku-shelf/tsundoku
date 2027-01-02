// The reader shell, route /read/:bookId (outside of the app layout, full-bleed).
// It loads the book, its merged settings and the stored position, picks the engine by file format
// and owns saving of settings and progress. Engines (see types.ts) only draw the content and the
// shared chrome. Engines are added in `engineFor` (settings.ts) and in the switch below, as lazily
// loaded chunks (comic viewer, foliate-js book engine, PDF.js).
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Suspense, useCallback, useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { api, ApiError } from '../api/client'
import type { Book, Progress } from '../api/books'
import { useAuth } from '../auth'
import { useRefresh } from '../components/DuplicateCovers'
import { flushMarks } from '../offline/marksQueue'
import { flushProgress } from '../offline/progressQueue'
import { holdOpen } from '../offline/removeRead'
import { redownload } from '../offline/store'
import { useReaderFullscreen } from './fullscreen'
import { useKeepAwake } from './keepAwake'
import { useMarks } from './marks/useMarks'
import { NightLight } from './night/NightLight'
import { CoverRemoved } from './RemoveCover'
import './reader.css'
import { engineFor, type BookSettings, type ComicSettings, type SettingsResponse } from './settings'
import type { FileJob } from './types'
import type { ReaderSettingsApi } from './useReaderSettings'
import { useReaderSettings } from './useReaderSettings'
import { useProgressSaver } from './useProgress'
import { LoadError } from '../components/LoadError'
import { lazyWithReload } from '../lib/lazyWithReload'

const ComicReader = lazyWithReload(() => import('./comic/ComicReader'))
const BookReader = lazyWithReload(() => import('./book/BookReader'))
const PdfReader = lazyWithReload(() => import('./pdf/PdfReader'))
const ComingSoon = lazyWithReload(() => import('./ComingSoon'))

type StoredProgress = Progress & { locator: string; completed: boolean }

/** A page was removed here: what undoes it, and where the reader was. */
type Removed = { job: FileJob; locator: string }

/** Sends what waits in the offline queues, without holding the reader up for long. */
const sendQueued = (queues: Promise<unknown>) => Promise.race([queues, new Promise((r) => setTimeout(r, 3000))])

export default function ReaderPage() {
  const { t } = useTranslation()
  const id = Number(useParams().bookId)
  const navigate = useNavigate()
  // 'always': a downloaded book opens without a connection (the service worker answers from the offline
  // cache); react-query would otherwise wait for the network to come back.
  const qc = useQueryClient()
  const refresh = useRefresh()
  const userId = useAuth().data?.user?.id
  // Counted up when the file changed: everything about it is loaded again and the session remounts.
  // `locator` overrides the stored position.
  const [rev, setRev] = useState<{ n: number; locator?: string }>({ n: 0 })
  const [removed, setRemoved] = useState<Removed | null>(null)
  const book = useQuery({ queryKey: rev.n ? ['book', id, rev.n] : ['book', id], queryFn: () => api<Book>('GET', `/books/${id}`), networkMode: 'always' })
  // Always fresh: the session below seeds its local state from these once.
  const settings = useQuery({
    queryKey: ['reader', 'settings', id],
    queryFn: () => api<SettingsResponse>('GET', `/reader/settings?book=${id}`),
    gcTime: 0,
    staleTime: 0,
    networkMode: 'always',
  })
  const progress = useQuery({
    queryKey: ['reader', 'progress', id, rev.n],
    queryFn: async () => {
      // Positions read offline go first, so the book resumes where the reading really stopped.
      if (navigator.onLine) await sendQueued(flushProgress())
      return api<StoredProgress | null>('GET', `/books/${id}/progress`)
    },
    gcTime: 0,
    staleTime: 0,
    networkMode: 'always',
  })

  useReaderFullscreen()
  useKeepAwake()
  // An open book is never removed from the device.
  useEffect(() => holdOpen(id), [id])

  // Full-bleed: no page scroll or pull-to-refresh behind the reader.
  useEffect(() => {
    document.documentElement.classList.add('reader-open')
    return () => document.documentElement.classList.remove('reader-open')
  }, [])

  const exit = useCallback(() => {
    // Back to where the reader was opened from, or to the series when opened directly.
    const idx = (window.history.state as { idx?: number } | null)?.idx ?? 0
    if (idx > 0) navigate(-1)
    else navigate(book.data?.series_id ? `/series/${book.data.series_id}` : '/', { replace: true })
  }, [navigate, book.data])

  const fileChanged = useCallback(
    async (locator?: string) => {
      // A downloaded copy is served first by the service worker: it goes before anything is loaded again.
      if (userId !== undefined) await redownload(id, userId).catch(() => {})
      refresh()
      void qc.invalidateQueries({ queryKey: ['book', id] })
      for (const key of ['pages', 'marks']) qc.removeQueries({ queryKey: ['reader', key, id] })
      setRev((r) => ({ n: r.n + 1, locator }))
    },
    [qc, refresh, id, userId],
  )
  const dismiss = useCallback(() => setRemoved(null), [])

  const failed = book.error ?? settings.error ?? progress.error
  let content
  if (failed) {
    content = (
      <div className="reader rd-fill" data-dark="false">
        <div className="rd-status">
          <LoadError kind={failed instanceof ApiError && failed.status === 404 ? 'notFound' : 'network'} message={failed instanceof ApiError && failed.status === 404 ? t('reader.notFound') : undefined}>
            <button type="button" className="btn" onClick={exit}>
              {t('reader.back')}
            </button>
          </LoadError>
        </div>
      </div>
    )
  } else if (!book.data || !settings.data || progress.data === undefined) {
    content = (
      <div className="reader rd-fill" data-dark="false" aria-busy="true">
        <div className="rd-status">{t('reader.loading')}</div>
      </div>
    )
  } else {
    content = (
      <Session
        key={rev.n}
        book={book.data}
        settingsData={settings.data}
        progress={progress.data}
        openAt={rev.locator}
        onExit={exit}
        removed={removed}
        onRemoved={(job, locator) => void fileChanged().then(() => setRemoved({ job, locator }))}
        onUndone={async (locator) => {
          await fileChanged(locator)
          setRemoved(null)
        }}
        onDismiss={dismiss}
      />
    )
  }
  // One night light for all of them: it stays when the session is loaded again.
  return (
    <>
      {content}
      <NightLight />
    </>
  )
}

type SessionProps = {
  book: Book
  settingsData: SettingsResponse
  progress: StoredProgress | null
  openAt?: string
  onExit: () => void
  removed: Removed | null
  onRemoved: (job: FileJob, locator: string) => void
  onUndone: (locator: string) => Promise<void>
  onDismiss: () => void
}

function Session({ book, settingsData, progress, openAt, onExit, removed, onRemoved, onUndone, onDismiss }: SessionProps) {
  const engine = engineFor(book.format)
  // PDFs use the fixed-layout (page image) settings of the reader type of their library.
  const settings = useReaderSettings(book, settingsData, engine === 'pdf')
  const { report, hold } = useProgressSaver(book.id, progress !== null && progress.percent > 0 && !progress.completed)
  const holdPosition = useCallback(
    async (on: boolean) => {
      await hold(on)
      // The server moves positions and marks with the pages: it needs all of them before that.
      if (on) await sendQueued(Promise.all([flushProgress(), flushMarks()]))
    },
    [hold],
  )
  const marks = useMarks(book.id)
  const { t } = useTranslation()
  // A finished book starts again from the beginning.
  // A position that is not an EPUB CFI (a Kobo e-reader stores its own kind) opens by percent instead.
  // An empty locator is a book marked as unread: start from the beginning.
  const stored = progress && !progress.completed && progress.locator !== '' ? progress.locator : null
  const resume = stored !== null && engine === 'epub' && !stored.startsWith('epubcfi(') ? `fraction:${progress?.percent ?? 0}` : stored
  const locator = openAt || resume
  const file = { holdPosition, onFileChanged: onRemoved }

  return (
    <>
      <Suspense
        fallback={
          <div className="reader rd-fill" data-dark="false" aria-busy="true">
            <div className="rd-status">{t('reader.loading')}</div>
          </div>
        }
      >
        {engine === 'comic' ? (
          <ComicReader book={book} settings={settings as unknown as ReaderSettingsApi<ComicSettings>} initialLocator={locator} onPosition={report} onExit={onExit} marks={marks} {...file} />
        ) : engine === 'epub' ? (
          <BookReader book={book} settings={settings as unknown as ReaderSettingsApi<BookSettings>} initialLocator={locator} onPosition={report} onExit={onExit} marks={marks} {...file} />
        ) : engine === 'pdf' ? (
          <PdfReader book={book} settings={settings as unknown as ReaderSettingsApi<ComicSettings>} initialLocator={locator} onPosition={report} onExit={onExit} marks={marks} {...file} />
        ) : (
          <div className="reader rd-fill" data-dark="false">
            <ComingSoon book={book} onExit={onExit} />
          </div>
        )}
      </Suspense>
      {removed && <CoverRemoved key={removed.job.id} job={removed.job} holdPosition={holdPosition} onUndone={() => onUndone(removed.locator)} onDismiss={onDismiss} />}
    </>
  )
}
