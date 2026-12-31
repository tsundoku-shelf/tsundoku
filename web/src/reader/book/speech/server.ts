// The voices of the server: audio is fetched per sentence and played by one audio element. The
// element and the request are handed in, so there is no DOM here.
import { SERVER_VOICE, type SpeechBackend, type Voice } from './backend.ts'

/** Without a graphics card the first sentence takes a while. */
export const SERVER_START_TIMEOUT = 60_000
/** Sentences whose audio is kept, for a new speed or a step back. */
const KEPT = 8
/** How often a busy server is asked again. */
const BUSY_TRIES = 20

export type ServerVoices = {
  /** False: no voice service is set up. */
  configured: boolean
  available: boolean
  voices: { id: string; name: string; langs: string[] }[]
}

export type AudioLike = Pick<HTMLAudioElement, 'play' | 'pause' | 'src' | 'currentTime' | 'duration' | 'ended' | 'playbackRate' | 'defaultPlaybackRate' | 'preservesPitch'> & {
  onplaying: unknown
  ontimeupdate: unknown
  onended: unknown
  onerror: unknown
  onpause: unknown
}

export type ServerDeps = {
  list: () => Promise<ServerVoices>
  /** The MP3 of a text. An error with `status` 429 or 503 is tried again after `retryAfter` seconds. */
  speech: (text: string, voice: string, lang: string, signal: AbortSignal) => Promise<Blob>
  audio: () => AudioLike
  url: { createObjectURL(blob: Blob): string; revokeObjectURL(url: string): void }
  wait?: (ms: number, signal: AbortSignal) => Promise<void>
}

export type ServerSpeech = SpeechBackend & {
  /** Has to be called within a click: browsers only let an element play that once played on one. */
  unlock(): void
  /** Asks for the voices (again). */
  refresh(): Promise<void>
  /** The first answer is in. */
  readonly loaded: boolean
  /** Set up, but it does not answer. */
  readonly down: boolean
}

export const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve, reject) => {
    const timer = setTimeout(resolve, ms)
    signal.addEventListener('abort', () => {
      clearTimeout(timer)
      reject(signal.reason)
    })
  })

/** A very short silent WAV. */
export function silence(): Blob {
  const data = new Uint8Array(44 + 80)
  const view = new DataView(data.buffer)
  const ascii = (at: number, s: string) => [...s].forEach((c, i) => view.setUint8(at + i, c.charCodeAt(0)))
  ascii(0, 'RIFF')
  view.setUint32(4, data.length - 8, true)
  ascii(8, 'WAVEfmt ')
  view.setUint32(16, 16, true)
  view.setUint16(20, 1, true)
  view.setUint16(22, 1, true)
  view.setUint32(24, 8000, true)
  view.setUint32(28, 8000, true)
  view.setUint16(32, 1, true)
  view.setUint16(34, 8, true)
  ascii(36, 'data')
  view.setUint32(40, 80, true)
  data.fill(128, 44)
  return new Blob([data], { type: 'audio/wav' })
}

type Entry = { audio: Promise<Blob>; abort: AbortController; done: boolean }

export function serverSpeech(deps: ServerDeps): ServerSpeech {
  let state: ServerVoices | null = null
  const listeners = new Set<() => void>()
  const entries = new Map<string, Entry>()
  /** Keys that are wanted: the spoken sentence first. */
  let current = ''
  let queue: { key: string; text: string; voice: string; lang: string }[] = []
  let element: AudioLike | null = null
  let unlocked = false
  let src = ''

  const keyOf = (text: string, voice: string, lang: string) => `${voice}\n${lang}\n${text}`

  const fetchAudio = async (text: string, voice: string, lang: string, signal: AbortSignal) => {
    for (let tries = 1; ; tries++) {
      try {
        return await deps.speech(text, voice.slice(SERVER_VOICE.length), lang.split(/[-_]/)[0], signal)
      } catch (e) {
        const { status, retryAfter } = e as { status?: number; retryAfter?: number }
        if ((status !== 429 && status !== 503) || tries >= BUSY_TRIES || signal.aborted) throw e
        await (deps.wait ?? sleep)((retryAfter || 2) * 1000, signal)
      }
    }
  }

  const load = (key: string, text: string, voice: string, lang: string): Entry => {
    let entry = entries.get(key)
    if (entry) {
      // Used again: the last to be dropped.
      entries.delete(key)
      entries.set(key, entry)
      return entry
    }
    const abort = new AbortController()
    entry = { audio: fetchAudio(text, voice, lang, abort.signal), abort, done: false }
    const made = entry
    entries.set(key, made)
    made.audio.then(
      () => {
        made.done = true
        next()
      },
      () => {
        if (entries.get(key) !== made) return
        entries.delete(key)
        // Not again at once; speaking it asks once more.
        queue = queue.filter((q) => q.key !== key)
        next()
      },
    )
    return made
  }

  /** One request at a time, so that the server makes the sentences in their order. */
  const next = () => {
    if ([...entries.values()].some((e) => !e.done)) return
    const q = queue.find((q) => !entries.has(q.key))
    if (q) load(q.key, q.text, q.voice, q.lang)
  }

  /** Gives up requests nobody waits for any more and forgets old audio. */
  const prune = () => {
    const wanted = new Set([current, ...queue.map((q) => q.key)])
    for (const [key, e] of entries) {
      if (wanted.has(key) || (e.done && entries.size <= KEPT)) continue
      e.abort.abort()
      entries.delete(key)
    }
  }

  const player = () => (element ??= deps.audio())
  const setSource = (blob: Blob) => {
    const el = player()
    revoke()
    src = deps.url.createObjectURL(blob)
    el.src = src
  }
  const revoke = () => {
    if (src) deps.url.revokeObjectURL(src)
    src = ''
  }
  const detach = () => {
    if (!element) return
    element.onplaying = element.ontimeupdate = element.onended = element.onerror = element.onpause = null
    element.pause()
  }

  return {
    available: () => !!state?.voices.length,
    voices: () =>
      (state?.available ? state.voices : []).map((v): Voice => ({ id: SERVER_VOICE + v.id, name: v.name, lang: v.langs[0] ?? '', local: false, isDefault: false, server: v.langs })),
    onVoicesChanged(fn) {
      listeners.add(fn)
      return () => void listeners.delete(fn)
    },
    async refresh() {
      try {
        state = await deps.list()
      } catch {
        // The app's server does not answer; whether there is a voice service stays as it was.
        state = { configured: state?.configured ?? false, available: false, voices: [] }
      }
      listeners.forEach((f) => f())
    },
    get loaded() {
      return state !== null
    },
    get down() {
      return !!state?.configured && !state.available
    },
    unlock() {
      if (unlocked) return
      unlocked = true
      setSource(silence())
      void player()
        .play()
        .catch(() => {
          unlocked = false
        })
    },
    startTimeout: () => SERVER_START_TIMEOUT,
    prepare(texts, o) {
      const voice = o.voice ?? ''
      queue = texts.map((text) => ({ key: keyOf(text, voice, o.lang), text, voice, lang: o.lang }))
      prune()
      next()
    },
    release() {
      current = ''
      queue = []
      prune()
    },
    speak(text, o) {
      const voice = o.voice ?? ''
      const key = keyOf(text, voice, o.lang)
      // A sentence that was not expected is a jump: what is being generated is given up before it is
      // asked for, so that it does not have to wait.
      if (!entries.has(key) && !queue.some((q) => q.key === key)) {
        for (const [k, e] of entries) {
          if (e.done) continue
          e.abort.abort()
          entries.delete(k)
        }
        queue = []
      }
      current = key
      queue = queue.filter((q) => q.key !== key)
      let stopped = false
      let reported = 0
      load(key, text, voice, o.lang).audio.then(
        (blob) => {
          if (stopped) return
          detach()
          setSource(blob)
          const el = player()
          // Setting the source resets the rate to the default one.
          el.defaultPlaybackRate = el.playbackRate = o.rate
          el.preservesPitch = true
          el.onplaying = () => o.onStart()
          // There are no word boundaries: the place is estimated from the time, in characters.
          el.ontimeupdate = () => {
            if (!(el.duration > 0)) return
            const at = Math.min(text.length - 1, Math.floor((el.currentTime / el.duration) * text.length))
            const word = text.lastIndexOf(' ', at) + 1
            if (word <= reported) return
            reported = word
            o.onBoundary(word)
          }
          el.onended = () => {
            revoke()
            o.onEnd()
          }
          el.onerror = () => o.onError('server')
          el.onpause = () => {
            if (!el.ended) o.onPause?.()
          }
          void el.play().catch(() => {
            if (!stopped) o.onError('server')
          })
        },
        (e: { missing?: boolean } | undefined) => {
          if (!stopped) o.onError(e?.missing ? 'missing' : 'server')
        },
      )
      return () => {
        if (stopped) return
        stopped = true
        detach()
        revoke()
      }
    },
  }
}
