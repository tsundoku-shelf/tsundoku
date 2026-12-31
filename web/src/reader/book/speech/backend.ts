// Who does the speaking: the voices of the browser (Web Speech API) and those of the voice service
// (server.ts) implement the same interface.

import type { Passage } from './sentences.ts'

export type Voice = {
  id: string
  name: string
  lang: string
  /** False: the text is sent to the provider of the voice. */
  local: boolean
  isDefault: boolean
  /** Set for voices of the server: the languages (two letters) they speak. */
  server?: readonly string[]
}

/** Ids of server voices begin like this, so that they cannot collide with those of the device. */
export const SERVER_VOICE = 'server:'
/** The device's own choice of a voice: offered where it lists none for the language. */
export const DEVICE_VOICE = 'device:'

export type SpeakOptions = {
  lang: string
  /** Id of a voice; without one the device chooses by `lang`. */
  voice?: string
  rate: number
  /** The passage the text is a sentence of; voices of the server speak it as a whole. */
  passage?: Passage
  onStart: () => void
  /** A word begins at character `char` of the text. */
  onBoundary: (char: number) => void
  onEnd: () => void
  /** The error code of the Web Speech API, or 'server'. */
  onError: (code: string) => void
  /** Something else paused the audio, e.g. a phone call. */
  onPause?: () => void
}

export type SpeechBackend = {
  available(): boolean
  voices(): Voice[]
  onVoicesChanged(fn: () => void): () => void
  /** Returns what stops this text again. */
  speak(text: string, options: SpeakOptions): () => void
  /** Gets the texts to be spoken next ready; what was prepared for others is given up. */
  prepare?: (texts: string[], options: Pick<SpeakOptions, 'lang' | 'voice'>) => void
  /** Reading has stopped: nothing is needed any more. */
  release?: () => void
  /** How long `speak` may take to start with this voice. */
  startTimeout?: (voice?: string) => number | undefined
}

type Scope = { speechSynthesis?: SpeechSynthesis; SpeechSynthesisUtterance?: typeof SpeechSynthesisUtterance }

export function webSpeech(scope: Scope = globalThis as Scope): SpeechBackend {
  // Chrome collects an utterance nothing refers to, and then its end is never reported.
  let current: SpeechSynthesisUtterance | null = null
  return {
    available: () => !!scope.speechSynthesis && typeof scope.SpeechSynthesisUtterance === 'function',
    voices: () => (scope.speechSynthesis?.getVoices() ?? []).map((v) => ({ id: v.voiceURI, name: v.name, lang: v.lang, local: v.localService, isDefault: v.default })),
    onVoicesChanged(fn) {
      const synth = scope.speechSynthesis
      synth?.addEventListener?.('voiceschanged', fn)
      return () => synth?.removeEventListener?.('voiceschanged', fn)
    },
    speak(text, o) {
      const synth = scope.speechSynthesis!
      const u = new scope.SpeechSynthesisUtterance!(text)
      u.lang = o.lang
      u.rate = o.rate
      const voice = o.voice ? synth.getVoices().find((v) => v.voiceURI === o.voice) : undefined
      if (voice) u.voice = voice
      u.onstart = () => o.onStart()
      u.onboundary = (e) => {
        if (!e.name || e.name === 'word') o.onBoundary(e.charIndex)
      }
      u.onend = () => o.onEnd()
      u.onerror = (e) => o.onError(e.error)
      current = u
      synth.speak(u)
      return () => {
        if (current !== u) return
        current = null
        synth.cancel()
      }
    },
  }
}

/**
 * One backend out of two: the voice id says who speaks. A sentence the server's voice cannot give
 * ('missing', see stored.ts) is spoken by one of the device, or skipped if there is none for it.
 */
export function combine(device: SpeechBackend, server: SpeechBackend, browserLang = () => globalThis.navigator?.language ?? ''): SpeechBackend {
  const of = (voice?: string) => (voice?.startsWith(SERVER_VOICE) ? server : device)
  return {
    available: () => device.available() || server.available(),
    voices: () => [...server.voices(), ...device.voices()],
    onVoicesChanged(fn) {
      const off = [server.onVoicesChanged(fn), device.onVoicesChanged(fn)]
      return () => off.forEach((f) => f())
    },
    speak(text, o) {
      if (of(o.voice) === device) return device.speak(text, o)
      let cancel = () => {}
      cancel = server.speak(text, {
        ...o,
        onError(code) {
          if (code !== 'missing') return o.onError(code)
          const voice = voicesFor(device.voices(), o.lang, browserLang())[0]
          if (!voice) return o.onEnd()
          cancel()
          cancel = device.speak(text, { ...o, voice: voice.id })
        },
      })
      return () => cancel()
    },
    prepare: (texts, o) => (of(o.voice) === server ? server.prepare?.(texts, o) : server.release?.()),
    release: () => server.release?.(),
    startTimeout: (voice) => of(voice).startTimeout?.(voice),
  }
}

const tag = (lang: string) => lang.replace('_', '-').toLowerCase()

/**
 * The voices for a language (its first two letters), the best first: those of the server in its
 * order, then voices on the device (the text stays there), then the region of the user's browser,
 * then the default one.
 */
export function voicesFor(voices: Voice[], lang: string, browserLang: string): Voice[] {
  const primary = tag(lang).split('-')[0]
  const region = tag(browserLang)
  const rank = (v: Voice) => (tag(v.lang) === region ? 2 : 0) + (v.local ? 4 : 0) + (v.isDefault ? 1 : 0)
  const server = voices.filter((v) => v.server?.includes(primary))
  const device = voices.filter((v) => !v.server && tag(v.lang).split('-')[0] === primary).sort((a, b) => rank(b) - rank(a))
  return [...server, ...device]
}

/**
 * For a device with speech synthesis: some list no voice for a language they can still speak. Beside
 * voices of the server the device stays a choice then.
 */
export function withDeviceDefault(voices: Voice[], lang: string): Voice[] {
  if (!voices.some((v) => v.server) || voices.some((v) => !v.server)) return voices
  return [...voices, { id: DEVICE_VOICE, name: '', lang, local: true, isDefault: false }]
}
