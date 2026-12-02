// The reader shell, route /read/:bookId (outside of the app layout, full-bleed).
// It loads the book, its merged settings and the stored position, picks the engine by file format
// and owns saving of settings and progress. Engines (see types.ts) only draw the content and the
// shared chrome. New engines (PDF via PDF.js) are added in `engineFor`
// (settings.ts) and in the switch below, ideally as lazily loaded chunks.
import { useQuery } from '@tanstack/react-query'
import { lazy, Suspense, useCallback, useEffect } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate, useParams } from 'react-router'
import { api, ApiError, type Book, type Progress } from '../api'
import './reader.css'
import { engineFor, type BookSettings, type ComicSettings, type SettingsResponse } from './settings'
import type { ReaderSettingsApi } from './useReaderSettings'
import { useReaderSettings } from './useReaderSettings'
import { useProgressSaver } from './useProgress'

const ComicReader = lazy(() => import('./comic/ComicReader'))
const BookReader = lazy(() => import('./book/BookReader'))
const ComingSoon = lazy(() => import('./ComingSoon'))

type StoredProgress = Progress & { locator: string; completed: boolean }

export default function ReaderPage() {
  const { t } = useTranslation()
  const id = Number(useParams().bookId)
  const navigate = useNavigate()
  const book = useQuery({ queryKey: ['book', id], queryFn: () => api<Book>('GET', `/books/${id}`) })
  // Always fresh: the session below seeds its local state from these once.
  const settings = useQuery({
    queryKey: ['reader', 'settings', id],
    queryFn: () => api<SettingsResponse>('GET', `/reader/settings?book=${id}`),
    gcTime: 0,
    staleTime: 0,
  })
  const progress = useQuery({
    queryKey: ['reader', 'progress', id],
    queryFn: () => api<StoredProgress | null>('GET', `/books/${id}/progress`),
    gcTime: 0,
    staleTime: 0,
  })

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

  const failed = book.error ?? settings.error ?? progress.error
  if (failed) {
    return (
      <div className="reader rd-fill" data-dark="false">
        <div className="rd-status">
          <p>{failed instanceof ApiError && failed.status === 404 ? t('reader.notFound') : t('errors.network')}</p>
          <button onClick={exit}>{t('reader.back')}</button>
        </div>
      </div>
    )
  }
  if (!book.data || !settings.data || progress.data === undefined) {
    return (
      <div className="reader rd-fill" data-dark="false" aria-busy="true">
        <div className="rd-status">{t('reader.loading')}</div>
      </div>
    )
  }
  return <Session book={book.data} settingsData={settings.data} progress={progress.data} onExit={exit} />
}

function Session({ book, settingsData, progress, onExit }: { book: Book; settingsData: SettingsResponse; progress: StoredProgress | null; onExit: () => void }) {
  const settings = useReaderSettings(book, settingsData)
  const report = useProgressSaver(book.id)
  const { t } = useTranslation()
  // A finished book starts again from the beginning.
  const locator = progress && !progress.completed ? progress.locator : null
  const engine = engineFor(book.format)

  return (
    <Suspense
      fallback={
        <div className="reader rd-fill" data-dark="false" aria-busy="true">
          <div className="rd-status">{t('reader.loading')}</div>
        </div>
      }
    >
      {engine === 'comic' ? (
        <ComicReader book={book} settings={settings as unknown as ReaderSettingsApi<ComicSettings>} initialLocator={locator} onPosition={report} onExit={onExit} />
      ) : engine === 'epub' ? (
        <BookReader book={book} settings={settings as unknown as ReaderSettingsApi<BookSettings>} initialLocator={locator} onPosition={report} onExit={onExit} />
      ) : (
        // The PDF engine plugs in here.
        <div className="reader rd-fill" data-dark="false">
          <ComingSoon book={book} onExit={onExit} />
        </div>
      )}
    </Suspense>
  )
}
