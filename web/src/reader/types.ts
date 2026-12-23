import type { Book } from '../api/books'
import type { Conversion } from '../api/conversions'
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
  /** `true` before the file is changed on the server (sends the position, then holds saving); `false` if it was not. */
  holdPosition: (on: boolean) => Promise<void>
  /** The file was changed (a page was removed): the shell reloads the book and offers to undo. */
  onFileChanged: (job: FileJob, locator: string) => void
}

/** The conversion job of a change to the file, as far as undoing it needs it. */
export type FileJob = Pick<Conversion, 'id' | 'can_restore'>

/** A page of a comic archive as listed by GET /books/{id}/pages. */
export type PageInfo = { n: number; width: number; height: number }
