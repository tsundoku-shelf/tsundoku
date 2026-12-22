import type { Book } from '../api'
import type { MarksApi } from './marks/useMarks'
import type { ReaderSettingsApi } from './useReaderSettings'

/**
 * What the reader shell hands to an engine (comic viewer now; EPUB and PDF later). The shell owns
 * loading, settings, progress saving and routing; the engine owns the viewport, its page-turn
 * setup and the content of the bottom bar, and draws the shared chrome (reader/Chrome.tsx).
 */
export type EngineProps<S> = {
  book: Book
  settings: ReaderSettingsApi<S>
  /** Stored position: a page number as string for page-based formats, a CFI for EPUB; null when new. */
  initialLocator: string | null
  /** Reports the position; the shell debounces it and saves it (and on hide/close). */
  onPosition: (locator: string, percent: number) => void
  /** Leaves the reader. */
  onExit: () => void
  /** Bookmarks and notes of the book. */
  marks: MarksApi
}

/** A page of a comic archive as listed by GET /books/{id}/pages. */
export type PageInfo = { n: number; width: number; height: number }
