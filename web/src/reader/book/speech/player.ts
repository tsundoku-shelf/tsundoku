// Reads sentence after sentence. No DOM and no React: the voice and the text are handed in.
import type { SpeechBackend } from './backend.ts'
import type { Passage } from './sentences.ts'

export type Pos = { section: number; sentence: number }
export type PlayerState = 'idle' | 'playing' | 'paused' | 'error'
export type PlayerError = 'noVoice' | 'stopped'

/** How many passages are prepared ahead. */
export const AHEAD = 2

type Said = { text: string; lang: string; passage?: Passage }

export type TextSource = {
  /** At once where possible: the first sentence has to be spoken within the click that asked for it. */
  sentences(section: number): readonly Said[] | Promise<readonly Said[]>
  /** The section before or after, null at the end of the book. */
  adjacent(section: number, dir: 1 | -1): number | null
}

export type PlayerOptions = {
  rate: () => number
  voice: (lang: string) => string | undefined
  onSentence: (pos: Pos, lang: string) => void
  onWord: (pos: Pos, char: number) => void
  onChange: () => void
  setTimeout?: (fn: () => void, ms: number) => unknown
  clearTimeout?: (timer: unknown) => void
}

/** A voice that has not begun after this long will not begin. */
export const START_TIMEOUT = 5000

export class Player {
  state: PlayerState = 'idle'
  error: PlayerError | null = null
  pos: Pos | null = null
  /** The sentence was asked for and has not begun yet. */
  loading = false
  private backend: SpeechBackend
  private source: TextSource
  private o: PlayerOptions
  /** Changes with every new order: what an older one still reports is ignored (cancel() fires events, sometimes late). */
  private run = 0
  private cancel: (() => void) | null = null
  private timer: unknown

  constructor(backend: SpeechBackend, source: TextSource, options: PlayerOptions) {
    this.backend = backend
    this.source = source
    this.o = options
  }

  start(pos: Pos) {
    this.order(pos, 1, true)
  }

  /** Not speechSynthesis.pause(): it does not work on Android. The sentence is spoken again on resume. */
  pause() {
    if (this.state !== 'playing') return
    this.halt()
    this.set('paused')
  }

  resume() {
    if ((this.state === 'paused' || this.state === 'error') && this.pos) this.order(this.pos, 1, true)
  }

  /** Speaks the current sentence again, for a new voice or speed. */
  restart() {
    if (this.state === 'playing' && this.pos) this.order(this.pos, 1, true)
  }

  /** To the sentence before or after; while paused it is only shown. */
  skip(dir: 1 | -1) {
    if (this.pos && this.state !== 'idle') this.order({ section: this.pos.section, sentence: this.pos.sentence + dir }, dir, this.state === 'playing')
  }

  stop() {
    this.halt()
    this.backend.release?.()
    this.pos = null
    this.set('idle')
  }

  private set(state: PlayerState, error: PlayerError | null = null) {
    this.state = state
    this.error = error
    this.o.onChange()
  }

  private halt() {
    this.run++
    this.loading = false
    this.clearTimer()
    const cancel = this.cancel
    this.cancel = null
    cancel?.()
  }

  private clearTimer() {
    ;(this.o.clearTimeout ?? ((t) => clearTimeout(t as ReturnType<typeof setTimeout>)))(this.timer)
  }

  private fail(error: PlayerError) {
    this.halt()
    this.set('error', error)
  }

  private order(pos: Pos, dir: 1 | -1, speak: boolean) {
    const from = this.pos
    this.halt()
    const run = this.run
    if (speak) this.set('playing')
    else this.set('paused')
    this.find(run, pos, dir, speak, from)
  }

  /** Goes to `pos`, or past the end of its section (sentence Infinity: the last one) on into the next with text. */
  private find(run: number, pos: Pos, dir: 1 | -1, speak: boolean, from: Pos | null) {
    const take = (list: readonly Said[]) => {
      if (run !== this.run) return
      const i = pos.sentence === Infinity ? list.length - 1 : pos.sentence
      if (i >= 0 && i < list.length) return this.say(run, { section: pos.section, sentence: i }, list, speak)
      const next = this.source.adjacent(pos.section, dir)
      if (next !== null) this.find(run, { section: next, sentence: dir > 0 ? 0 : Infinity }, dir, speak, from)
      else if (dir > 0) this.stop()
      // Back from the first sentence of the book: stay.
      else if (from) this.find(run, from, 1, speak, null)
    }
    const list = this.source.sentences(pos.section)
    if ('then' in list) {
      // Remembered already, so that pausing while the section loads does not go back.
      this.pos = pos
      list.then(take, () => {
        if (run === this.run) this.fail('stopped')
      })
    } else take(list)
  }

  private say(run: number, pos: Pos, list: readonly Said[], speak: boolean) {
    const sentence = list[pos.sentence]
    this.pos = pos
    this.o.onSentence(pos, sentence.lang)
    if (!speak || run !== this.run) return
    const current = () => run === this.run
    const started = () => {
      if (!current()) return
      this.clearTimer()
      if (this.loading) {
        this.loading = false
        this.o.onChange()
      }
    }
    const voice = this.o.voice(sentence.lang)
    this.timer = (this.o.setTimeout ?? setTimeout)(() => {
      if (current()) this.fail('stopped')
    }, this.backend.startTimeout?.(voice) ?? START_TIMEOUT)
    this.loading = true
    this.o.onChange()
    try {
      this.cancel = this.backend.speak(sentence.text, {
        lang: sentence.lang,
        voice,
        rate: this.o.rate(),
        passage: sentence.passage,
        onStart: started,
        onBoundary: (char) => {
          if (!current()) return
          started()
          this.o.onWord(pos, char)
        },
        onEnd: () => {
          if (!current()) return
          this.clearTimer()
          this.cancel = null
          const next = { section: pos.section, sentence: pos.sentence + 1 }
          // At once, also in a section that had to be loaded: audio that runs on is only taken over within this call.
          if (next.sentence < list.length) this.say(++this.run, next, list, true)
          else this.find(++this.run, next, 1, true, pos)
        },
        onError: (code) => {
          if (current()) this.fail(code === 'language-unavailable' || code === 'voice-unavailable' ? 'noVoice' : 'stopped')
        },
        onPause: () => {
          if (current()) this.pause()
        },
      })
    } catch {
      this.fail('stopped')
      return
    }
    if (current()) this.ahead(run, pos, sentence, voice)
  }

  /** Has the next passages of the same language prepared, also those of the following sections. */
  private ahead(run: number, pos: Pos, said: Said, voice: string | undefined) {
    if (!this.backend.prepare) return
    const { lang } = said
    const textOf = (s: Said) => s.passage?.text ?? s.text
    const own = textOf(said)
    const texts: string[] = []
    const give = () => {
      if (run === this.run) this.backend.prepare?.(texts, { lang, voice })
    }
    const walk = (section: number, from: number) => {
      const take = (list: readonly Said[]) => {
        if (run !== this.run) return
        for (let i = from; i < list.length && texts.length < AHEAD; i++) {
          if (list[i].lang !== lang) return give()
          const text = textOf(list[i])
          if (text !== own && !texts.includes(text)) texts.push(text)
        }
        const next = texts.length < AHEAD ? this.source.adjacent(section, 1) : null
        if (next === null) give()
        else walk(next, 0)
      }
      const list = this.source.sentences(section)
      if ('then' in list) list.then(take, give)
      else take(list)
    }
    walk(pos.section, pos.sentence + 1)
  }
}
