// Connects the player to the book: highlights the spoken sentence, keeps the page with it and starts
// again where the reader goes by hand.
import { useEffect, useState, useSyncExternalStore } from 'react'
import { api, apiBlob } from '../../../api/client'
import type { NarrationState } from '../../../api/narration'
import { openOfflineCache } from '../../../offline/cache'
import { countInput } from '../../keepAwake'
import type { BookController } from '../controller'
import { combine, SERVER_VOICE, voicesFor, webSpeech, withDeviceDefault, type Voice } from './backend'
import { connectMediaSession } from './mediaSession'
import { Player, type Pos } from './player'
import { loadPrefs, savePrefs } from './prefs'
import { serverSpeech, type ServerVoices } from './server'
import { openStored, storedSpeech, withNarration, type Stored } from './stored'

/** What the hook needs to know about the book and the page it follows. */
export type SpeechView = {
  bookId: number
  title: string
  author: string
  paged: boolean
  /** The normal turn to the next spread. */
  turn: () => void
  /** Where the speech bar begins to cover the scrolled text. */
  floor: () => number | undefined
}

/** A list of voices that takes longer is not waited for. */
const LIST_TIMEOUT = 5000

const device = webSpeech()

const same = (a: Pos | null, b: Pos) => a?.section === b.section && a.sentence === b.sentence
const short = (lang: string) => lang.slice(0, 2).toLowerCase()

function createSession(ctl: BookController, initial: SpeechView) {
  let view = initial
  /** The narration saved on this device, once it has been looked for. */
  let stored: Stored | null = null
  let looked = false
  /** The voice of the narration on the server, also of an unfinished one: what it has is played already. */
  let remote = ''
  const storedId = () => (stored ? SERVER_VOICE + stored.voice : '')
  /** The voice service can be asked. */
  const reachable = () => navigator.onLine && server.available() && !server.down
  const server = serverSpeech({
    list: () => api<ServerVoices>('GET', '/speech', undefined, { signal: AbortSignal.timeout(LIST_TIMEOUT) }),
    speech: storedSpeech({
      stored: () => stored,
      online: () => navigator.onLine,
      reachable,
      speech: (text, voice, lang, signal) => apiBlob(`/books/${view.bookId}/speech`, { text, voice, lang }, signal),
    }),
    audio: () => new Audio(),
    url: URL,
    decode: async (data) => {
      const audio = await new OfflineAudioContext(1, 1, 24_000).decodeAudioData(data)
      return { samples: audio.getChannelData(0), rate: audio.sampleRate }
    },
  })
  const backend = combine(device, server)
  let prefs = loadPrefs()
  let lang = ''
  let open = false
  /** Read was pressed before the voices of the server were known. */
  let waiting = false
  /** The voice of each language while the bar is open: it never changes behind the listener's back. */
  let pinned: Record<string, string> = {}
  let version = 0
  const listeners = new Set<() => void>()
  const notify = () => {
    version++
    listeners.forEach((f) => f())
  }
  // Without a connection only the voices of the device and that of a saved narration are offered.
  const voices = (of: string): Voice[] => {
    const all = backend.voices().filter((v) => !v.server || navigator.onLine)
    const list = voicesFor(stored ? withNarration(all, stored) : all, of, navigator.language)
    return device.available() ? withDeviceDefault(list, of) : list
  }
  const bookLang = () => ctl.bookLang() || navigator.language
  const spokenLang = () => lang || bookLang()
  const pick = (of: string) => {
    const list = voices(of)
    const chosen = prefs.voices[short(of)]
    const found = list.find((x) => x.id === chosen)?.id
    const saved = storedId()
    // Without the server the saved narration is preferred to all but a chosen voice of the device.
    if (saved && !reachable() && !(found && !found.startsWith(SERVER_VOICE)) && list.some((x) => x.id === saved)) return saved
    // Nothing chosen: the voice that has narrated the book, if it speaks this language.
    const narrated = saved || remote
    if (!chosen && navigator.onLine && list.some((x) => x.id === narrated)) return narrated
    // A chosen server voice whose service does not answer is an error to show, not a reason to take another.
    if (!found && chosen?.startsWith(SERVER_VOICE) && server.down && navigator.onLine) return chosen
    return found ?? list[0]?.id
  }
  const voiceOf = (of: string) => pinned[short(of)] ?? pick(of)

  /** A sentence that was on screen when reading began there: the page stays, even if it begins on the page before. */
  let anchor: Pos | null = null
  /** The spread the voice turned to: that turn is not the reader's. */
  let turning: number | null = null
  /** The reader moved while paused: resume reads what is on screen then. */
  let moved = false

  const follow = (pos: Pos, char: number, word: boolean) => {
    const where = ctl.speechPlace(pos, char, view.floor())
    if (where === 'next' && view.paged) {
      turning = ctl.index + 1
      view.turn()
      // Within a sentence only the step onwards counts; its start may be left behind.
    } else if (where === 'next' || (!word && where === 'elsewhere')) void ctl.speechReveal(pos, char)
  }

  const player: Player = new Player(
    backend,
    { sentences: (s) => ctl.speechSentences(s), adjacent: (s, dir) => ctl.nextSection(s, dir) },
    {
      rate: () => prefs.rate,
      voice: (l) => {
        const id = voiceOf(l)
        if (id) pinned[short(l)] = id
        return id
      },
      onSentence: (pos, l) => {
        lang = l
        countInput()
        ctl.showSpeech(pos)
        turning = null
        if (!same(anchor, pos)) {
          anchor = null
          follow(pos, 0, false)
        }
        notify()
      },
      onWord: (pos, char) => follow(pos, char, true),
      onChange: () => {
        if (player.state === 'idle') ctl.showSpeech(null)
        notify()
      },
    },
  )

  const begin = () => {
    const at = ctl.speechStart()
    if (!at) {
      if (player.state === 'idle') open = false
      return notify()
    }
    open = true
    moved = false
    anchor = at.visible ? at.pos : null
    player.start(at.pos)
    notify()
  }
  /** Within the click: lets the browser play later, when the audio is there. */
  const unlock = () => {
    if (!looked || stored || (navigator.onLine && (!server.loaded || server.available() || server.down))) server.unlock()
  }
  const remoteVoice = async () => {
    if (!navigator.onLine) return ''
    try {
      const { narration } = await api<NarrationState>('GET', `/books/${view.bookId}/narration`, undefined, { signal: AbortSignal.timeout(LIST_TIMEOUT) })
      return narration ? SERVER_VOICE + narration.voice : ''
    } catch {
      return ''
    }
  }
  let looking: Promise<void> | null = null
  const look = () =>
    (looking ??= openOfflineCache()
      .then((cache) => openStored(view.bookId, cache))
      .catch(() => null)
      .then(async (s) => {
        stored = s
        if (!s) remote = await remoteVoice()
        looked = true
        notify()
      }))
  let asked: Promise<void> | null = null
  const refresh = () =>
    (asked ??= server.refresh().finally(() => {
      asked = null
    }))
  const start = () => {
    unlock()
    const known = () => server.loaded || !navigator.onLine
    if (looked && known()) return begin()
    // Browsers that only speak right after a click get one now.
    if (device.available()) window.speechSynthesis.speak(new SpeechSynthesisUtterance(''))
    open = true
    waiting = true
    notify()
    void Promise.all([look(), known() ? null : refresh()]).then(() => {
      if (!waiting) return
      waiting = false
      begin()
    })
  }
  const resume = () => {
    if (moved || player.state === 'idle') return start()
    unlock()
    player.resume()
  }
  const close = () => {
    open = false
    waiting = false
    pinned = {}
    player.stop()
    notify()
  }

  const onNavigate = (how: 'turn' | 'jump' | 'scroll') => {
    if (player.state === 'idle') return
    if (how === 'turn' && turning === ctl.index) {
      turning = null
      return
    }
    // Scrolling on while the sentence stays in view changes nothing.
    if (how === 'scroll' && player.pos) {
      const where = ctl.speechPlace(player.pos, 0)
      if (where === 'visible' || where === 'unknown') return
    }
    if (player.state === 'playing') start()
    else {
      moved = true
      // What was being fetched ahead is not where the reader is now.
      backend.release?.()
    }
  }

  const skip = (dir: 1 | -1) => {
    moved = false
    anchor = null
    unlock()
    player.skip(dir)
  }
  const toggle = () => {
    if (!open) start()
    else if (waiting) close()
    else if (player.state === 'playing') player.pause()
    else resume()
  }

  const session = {
    subscribe: (fn: () => void) => {
      listeners.add(fn)
      return () => void listeners.delete(fn)
    },
    version: () => version,
    follows(v: SpeechView) {
      view = v
    },
    /** Listens to the book and the page; returns what stops everything. */
    connect() {
      const offNav = ctl.onNavigate(onNavigate)
      const offVoices = backend.onVoicesChanged(notify)
      const online = () => {
        void refresh()
        notify()
      }
      const media = connectMediaSession(session)
      const offMedia = session.subscribe(media.update)
      window.addEventListener('pagehide', close)
      window.addEventListener('online', online)
      window.addEventListener('offline', notify)
      void refresh()
      void look()
      return () => {
        offNav()
        offVoices()
        window.removeEventListener('pagehide', close)
        window.removeEventListener('online', online)
        window.removeEventListener('offline', notify)
        close()
        offMedia()
        media.close()
      }
    },
    /** Whether there is anything to read with. */
    get available() {
      return device.available() || voices(bookLang()).length > 0
    },
    get open() {
      return open
    },
    get state() {
      return waiting ? 'playing' : player.state
    },
    /** A voice of the server is being waited for. */
    get loading() {
      return waiting || (player.loading && !!voiceOf(spokenLang())?.startsWith(SERVER_VOICE))
    },
    get error() {
      if (!player.error) return null
      if (voiceOf(spokenLang())?.startsWith(SERVER_VOICE)) return 'server'
      // Without any voice for the language that is the likelier reason.
      return !voices(spokenLang()).length ? 'noVoice' : player.error
    },
    get title() {
      return view.title
    },
    get author() {
      return view.author
    },
    get rate() {
      return prefs.rate
    },
    get voices() {
      return voices(spokenLang())
    },
    get voice() {
      return voiceOf(spokenLang()) ?? ''
    },
    start,
    close,
    pause: () => player.pause(),
    toggle,
    skip,
    retry() {
      unlock()
      if (server.down) void refresh().then(resume)
      else resume()
    },
    setRate(rate: number) {
      prefs = { ...prefs, rate }
      savePrefs(prefs)
      player.restart()
      notify()
    },
    setVoice(id: string) {
      const key = short(spokenLang())
      prefs = { ...prefs, voices: { ...prefs.voices, [key]: id } }
      pinned[key] = id
      savePrefs(prefs)
      unlock()
      // After a failure the new voice begins at once.
      if (player.state === 'error') resume()
      else player.restart()
      notify()
    },
    /** Whether the turn to spread `i` is the voice's own. */
    turnsTo: (i: number) => turning === i,
  }
  return session
}

export type Speech = ReturnType<typeof createSession>

export function useSpeech(ctl: BookController, view: SpeechView): Speech {
  const [session] = useState(() => createSession(ctl, view))
  useEffect(() => session.follows(view))
  useSyncExternalStore(session.subscribe, session.version)
  useEffect(() => session.connect(), [session])
  return session
}
