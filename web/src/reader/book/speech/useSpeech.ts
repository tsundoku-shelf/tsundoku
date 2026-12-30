// Connects the player to the book: highlights the spoken sentence, keeps the page with it and starts
// again where the reader goes by hand.
import { useEffect, useState, useSyncExternalStore } from 'react'
import { countInput } from '../../keepAwake'
import type { BookController } from '../controller'
import { voicesFor, webSpeech } from './backend'
import { Player, type Pos } from './player'
import { loadPrefs, savePrefs } from './prefs'

/** What the hook needs to know about the page it follows. */
export type SpeechView = {
  paged: boolean
  /** The normal turn to the next spread. */
  turn: () => void
  /** Where the speech bar begins to cover the scrolled text. */
  floor: () => number | undefined
}

const backend = webSpeech()

const same = (a: Pos | null, b: Pos) => a?.section === b.section && a.sentence === b.sentence

function createSession(ctl: BookController) {
  let view: SpeechView = { paged: true, turn: () => {}, floor: () => undefined }
  let prefs = loadPrefs()
  let lang = ''
  let open = false
  let version = 0
  const listeners = new Set<() => void>()
  const notify = () => {
    version++
    listeners.forEach((f) => f())
  }
  const voices = (of: string) => voicesFor(backend.voices(), of, navigator.language)
  const bookLang = () => ctl.bookLang() || navigator.language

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

  const player = new Player(
    backend,
    { sentences: (s) => ctl.speechSentences(s), adjacent: (s, dir) => ctl.nextSection(s, dir) },
    {
      rate: () => prefs.rate,
      voice: (l) => {
        const list = voices(l)
        const chosen = prefs.voices[l.slice(0, 2).toLowerCase()]
        return (list.find((x) => x.id === chosen) ?? list[0])?.id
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

  const start = () => {
    const at = ctl.speechStart()
    if (!at) return
    open = true
    moved = false
    anchor = at.visible ? at.pos : null
    player.start(at.pos)
    notify()
  }
  const resume = () => {
    if (moved || player.state === 'idle') return start()
    player.resume()
  }
  const close = () => {
    open = false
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
    else moved = true
  }

  return {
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
      window.addEventListener('pagehide', close)
      return () => {
        offNav()
        offVoices()
        window.removeEventListener('pagehide', close)
        close()
      }
    },
    get open() {
      return open
    },
    get state() {
      return player.state
    },
    get error() {
      // Without any voice for the language that is the likelier reason.
      return player.error && !voices(lang || bookLang()).length ? 'noVoice' : player.error
    },
    get rate() {
      return prefs.rate
    },
    get voices() {
      return voices(lang || bookLang())
    },
    get voice() {
      const list = voices(lang || bookLang())
      const chosen = prefs.voices[(lang || bookLang()).slice(0, 2).toLowerCase()]
      return (list.find((x) => x.id === chosen) ?? list[0])?.id ?? ''
    },
    start,
    close,
    pause: () => player.pause(),
    toggle() {
      if (!open) start()
      else if (player.state === 'playing') player.pause()
      else resume()
    },
    skip(dir: 1 | -1) {
      moved = false
      anchor = null
      player.skip(dir)
    },
    retry: resume,
    setRate(rate: number) {
      prefs = { ...prefs, rate }
      savePrefs(prefs)
      player.restart()
      notify()
    },
    setVoice(id: string) {
      prefs = { ...prefs, voices: { ...prefs.voices, [(lang || bookLang()).slice(0, 2).toLowerCase()]: id } }
      savePrefs(prefs)
      player.restart()
      notify()
    },
    /** Whether the turn to spread `i` is the voice's own. */
    turnsTo: (i: number) => turning === i,
  }
}

export type Speech = ReturnType<typeof createSession>

export const speechAvailable = backend.available()

export function useSpeech(ctl: BookController, view: SpeechView): Speech {
  const [session] = useState(() => createSession(ctl))
  useEffect(() => session.follows(view))
  useSyncExternalStore(session.subscribe, session.version)
  useEffect(() => session.connect(), [session])
  return session
}
