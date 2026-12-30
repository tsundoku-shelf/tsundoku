// Who does the speaking. Only the voices of the browser (Web Speech API) so far; a server voice or a
// bridge in the Android app would implement the same interface.

export type Voice = {
  id: string
  name: string
  lang: string
  /** False: the text is sent to the provider of the voice. */
  local: boolean
  isDefault: boolean
}

export type SpeakOptions = {
  lang: string
  /** Id of a voice; without one the device chooses by `lang`. */
  voice?: string
  rate: number
  onStart: () => void
  /** A word begins at character `char` of the text. */
  onBoundary: (char: number) => void
  onEnd: () => void
  /** The error code of the Web Speech API. */
  onError: (code: string) => void
}

export type SpeechBackend = {
  available(): boolean
  voices(): Voice[]
  onVoicesChanged(fn: () => void): () => void
  /** Returns what stops this text again. */
  speak(text: string, options: SpeakOptions): () => void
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

const tag = (lang: string) => lang.replace('_', '-').toLowerCase()

/**
 * The voices for a language (its first two letters), the best first: voices on the device (the text
 * stays there), then the region of the user's browser, then the default one.
 */
export function voicesFor(voices: Voice[], lang: string, browserLang: string): Voice[] {
  const primary = tag(lang).split('-')[0]
  const region = tag(browserLang)
  const rank = (v: Voice) => (tag(v.lang) === region ? 2 : 0) + (v.local ? 4 : 0) + (v.isDefault ? 1 : 0)
  return voices.filter((v) => tag(v.lang).split('-')[0] === primary).sort((a, b) => rank(b) - rank(a))
}
