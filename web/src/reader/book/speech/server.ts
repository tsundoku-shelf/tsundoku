// The voices of the server: audio is fetched per passage (several sentences, see sentences.ts) and
// played by one audio element, which runs on from sentence to sentence. The element, the request and
// the decoder are handed in, so there is no DOM here.
import { SERVER_VOICE, type SpeakOptions, type SpeechBackend, type Voice } from './backend.ts'
import { sentenceTimes } from './boundaries.ts'

/** Without a graphics card the first passage takes a while. */
export const SERVER_START_TIMEOUT = 60_000
/** Passages whose audio is kept, for a new speed or a step back. */
const KEPT = 8
/** How often a busy server is asked again. */
const BUSY_TRIES = 20
/** A start within a passage does not wait longer than this for its audio to be measured. */
const MEASURE_TIMEOUT = 2000

export type ServerVoices = {
  /** False: no voice service is set up. */
  configured: boolean
  available: boolean
  voices: { id: string; name: string; langs: string[] }[]
}

export type AudioLike = Pick<HTMLAudioElement, 'play' | 'pause' | 'src' | 'currentTime' | 'duration' | 'ended' | 'playbackRate' | 'defaultPlaybackRate' | 'preservesPitch'> & {
  onloadedmetadata: unknown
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
  /** The samples of an MP3, to find the pauses in it; without, the sentences are estimated by their length. */
  decode?: (data: ArrayBuffer) => Promise<{ samples: Float32Array; rate: number }>
  setTimeout?: (fn: () => void, ms: number) => unknown
  clearTimeout?: (timer: unknown) => void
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

type Entry = {
  audio: Promise<Blob>
  abort: AbortController
  done: boolean
  /** Where its sentences begin, in seconds, once measured. */
  times?: number[]
  measured?: Promise<void>
}

/** A sentence that was asked for. */
type Heard = { text: string; index: number; o: SpeakOptions; word: number; stopped: boolean }

/** The audio that plays. */
type Clip = {
  entry: Entry
  text: string
  starts: readonly number[]
  voice: string
  lang: string
  rate: number
  /** The sentence being heard. */
  now: Heard
  /** Its end is being reported: an order for the sentence that follows takes the audio over. */
  handover: boolean
}

export function serverSpeech(deps: ServerDeps): ServerSpeech {
  let state: ServerVoices | null = null
  const listeners = new Set<() => void>()
  const entries = new Map<string, Entry>()
  /** Keys that are wanted: the spoken passage first. */
  let current = ''
  let queue: { key: string; text: string; voice: string; lang: string }[] = []
  let element: AudioLike | null = null
  let unlocked = false
  let src = ''
  let clip: Clip | null = null
  let timer: unknown

  const later = (fn: () => void, ms: number) => (deps.setTimeout ?? setTimeout)(fn, ms)
  const forget = (t: unknown) => (deps.clearTimeout ?? ((x) => clearTimeout(x as ReturnType<typeof setTimeout>)))(t)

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

  /** One request at a time, so that the server makes the passages in their order. */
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
    element.onloadedmetadata = element.onplaying = element.ontimeupdate = element.onended = element.onerror = element.onpause = null
    element.pause()
  }
  /** Stops the audio. */
  const halt = () => {
    clip = null
    forget(timer)
    detach()
    revoke()
  }

  /** Looks for the pauses of a passage, once; any failure leaves the estimate. */
  const measure = (entry: Entry, blob: Blob, text: string, starts: readonly number[]) =>
    (entry.measured ??= (async () => {
      try {
        const { samples, rate } = await deps.decode!(await blob.arrayBuffer())
        entry.times = sentenceTimes(samples, rate, text, starts)
      } catch {
        // the lengths of the sentences have to do
      }
      if (clip?.entry === entry) arm()
    })())

  const startOf = (c: Clip, index: number) => c.entry.times?.[index] ?? (c.starts[index] / c.text.length) * player().duration

  /** Ends the sentence heard while the audio runs on; false if nobody took the audio over, which stops it. */
  const pass = (c: Clip) => {
    c.handover = true
    c.now.o.onEnd()
    if (clip !== c) return false
    if (c.handover) halt()
    return clip === c
  }
  /** Reports the sentences whose end has been passed, and waits for the next end. */
  const check = () => {
    const c = clip
    if (!c) return
    while (c.now.index < c.starts.length - 1 && player().currentTime >= startOf(c, c.now.index + 1) - 0.01) if (!pass(c)) return
    arm()
  }
  /** timeupdate fires only a few times a second: a timer is finer. */
  const arm = () => {
    forget(timer)
    const c = clip
    if (!c || c.now.index >= c.starts.length - 1) return
    const left = startOf(c, c.now.index + 1) - player().currentTime
    if (left >= 0) timer = later(check, Math.max(20, (left * 1000) / c.rate))
  }
  /** There are no word boundaries: the place is estimated from the time, in characters. */
  const word = (c: Clip) => {
    const el = player()
    const { now } = c
    const from = startOf(c, now.index)
    const to = now.index < c.starts.length - 1 ? startOf(c, now.index + 1) : el.duration
    if (!(to > from) || el.currentTime < from) return
    const at = Math.min(now.text.length - 1, Math.floor(((el.currentTime - from) / (to - from)) * now.text.length))
    const begin = now.text.lastIndexOf(' ', at) + 1
    if (begin <= now.word) return
    now.word = begin
    now.o.onBoundary(begin)
  }

  /** Plays the audio from the sentence `heard.index` on. */
  const play = (blob: Blob, c: Clip) => {
    halt()
    setSource(blob)
    clip = c
    const el = player()
    const first = c.now.index
    // Setting the source resets the rate to the default one.
    el.defaultPlaybackRate = el.playbackRate = c.rate
    el.preservesPitch = true
    el.onloadedmetadata = () => {
      if (first > 0) el.currentTime = startOf(c, first)
    }
    el.onplaying = () => {
      c.now.o.onStart()
      arm()
    }
    el.ontimeupdate = () => {
      check()
      if (clip === c) word(c)
    }
    el.onended = () => {
      // Sentences that were not reported in time are gone through, not spoken again.
      while (c.now.index < c.starts.length - 1) if (!pass(c)) return
      clip = null
      forget(timer)
      revoke()
      c.now.o.onEnd()
    }
    el.onerror = () => c.now.o.onError('server')
    el.onpause = () => {
      if (!el.ended) c.now.o.onPause?.()
    }
    void el.play().catch(() => {
      if (clip === c) c.now.o.onError('server')
    })
  }

  const cancel = (heard: Heard) => () => {
    if (heard.stopped) return
    heard.stopped = true
    if (clip?.now === heard) halt()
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
      const { passage } = o
      const heard: Heard = { text, index: passage?.index ?? 0, o, word: 0, stopped: false }
      const c = clip
      if (c?.handover && passage?.text === c.text && heard.index === c.now.index + 1 && voice === c.voice && o.lang === c.lang && o.rate === c.rate) {
        c.now = heard
        c.handover = false
        o.onStart()
        return cancel(heard)
      }
      // Not without one: that would pause the silence that unlocks the element.
      if (c) halt()
      const whole = passage?.text ?? text
      // A passage that was not expected is a jump: what is being generated is given up before it is
      // asked for, so that it does not have to wait.
      const first = keyOf(whole, voice, o.lang)
      if (!entries.has(first) && !queue.some((q) => q.key === first)) {
        for (const [k, e] of entries) {
          if (e.done) continue
          e.abort.abort()
          entries.delete(k)
        }
        queue = []
      }
      const get = (spoken: string, starts: readonly number[]) => {
        const key = keyOf(spoken, voice, o.lang)
        current = key
        queue = queue.filter((q) => q.key !== key)
        const entry = load(key, spoken, voice, o.lang)
        entry.audio.then(
          async (blob) => {
            if (heard.stopped) return
            if (starts.length > 1 && deps.decode) {
              const measured = measure(entry, blob, spoken, starts)
              // To begin within the passage its pauses are needed first; else they may follow.
              if (heard.index > 0) {
                let guard: unknown
                await Promise.race([measured, new Promise<void>((resolve) => (guard = later(resolve, MEASURE_TIMEOUT)))])
                forget(guard)
                if (heard.stopped) return
              }
            }
            play(blob, { entry, text: spoken, starts, voice, lang: o.lang, rate: o.rate, now: heard, handover: false })
          },
          (e: { missing?: boolean } | undefined) => {
            if (heard.stopped) return
            // Without the passage the sentence alone may still be there: narrations made earlier hold sentences.
            if (spoken !== text) {
              heard.index = 0
              return get(text, [0])
            }
            o.onError(e?.missing ? 'missing' : 'server')
          },
        )
      }
      get(whole, passage?.starts ?? [0])
      return cancel(heard)
    },
  }
}
