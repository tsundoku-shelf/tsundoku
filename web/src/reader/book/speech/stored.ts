// The narration saved on the device (offline/narration.ts): looks sentences up in it. No DOM: the
// cache is handed in. The index stays in memory, the parts are read when needed.
import { partOf, partUrl, VERSION_HEADER, type StoredIndex } from '../../../offline/narration.ts'
import { narrationIndexUrl } from '../../../offline/shared.ts'
import { SERVER_VOICE, type Voice } from './backend.ts'

export type Stored = {
  /** Id of the voice at the service, without the prefix. */
  voice: string
  voiceName: string
  langs: string[]
  /** The audio of a text: a passage, or a sentence in narrations made earlier; null if the narration has none for it. */
  get(text: string, lang: string): Promise<Blob | null>
}

const primary = (lang: string) => lang.split(/[-_]/)[0].toLowerCase()

/** The key of a text, the same as on the server. */
export async function sentenceKey(lang: string, text: string): Promise<string> {
  const hash = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(`${primary(lang)}\n${text.trim()}`))
  return Array.from(new Uint8Array(hash, 0, 16), (b) => b.toString(16).padStart(2, '0')).join('')
}

export async function openStored(bookId: number, cache: Pick<Cache, 'match'>): Promise<Stored | null> {
  const hit = await cache.match(narrationIndexUrl(bookId), { ignoreVary: true })
  if (!hit) return null
  const index = (await hit.json()) as StoredIndex
  const places = new Map(index.sentences.map(([key, offset, length]) => [key, [offset, length]]))
  return {
    voice: index.voice,
    voiceName: index.voice_name,
    langs: index.langs,
    async get(text, lang) {
      // A book that does not name its language got that of the browser that narrated it.
      let place: number[] | undefined
      for (const l of [lang, ...index.langs]) if ((place = places.get(await sentenceKey(l, text)))) break
      if (!place) return null
      const [offset, length] = place
      const n = partOf(index.parts, offset)
      const part = await cache.match(partUrl(bookId, n), { ignoreVary: true })
      // Gone or replaced since the index was read.
      if (!part || part.headers.get(VERSION_HEADER) !== index.version) return null
      const at = offset - index.parts[n]
      return (await part.blob()).slice(at, at + length, 'audio/mpeg')
    },
  }
}

export type StoredSpeechDeps = {
  stored: () => Stored | null
  online: () => boolean
  /** The voice service can be asked. */
  reachable: () => boolean
  speech: (text: string, voice: string, lang: string, signal: AbortSignal) => Promise<Blob>
}

const missing = () => Object.assign(new Error('not in the narration'), { missing: true })

/**
 * The `speech` of the server voices: what is wanted in the narration's voice is taken from the saved
 * narration first. What that lacks is asked for; where this cannot work the error says `missing`.
 */
export function storedSpeech(deps: StoredSpeechDeps): StoredSpeechDeps['speech'] {
  return async (text, voice, lang, signal) => {
    const stored = deps.stored()
    if (!stored || stored.voice !== voice) {
      if (stored && !deps.online()) throw missing()
      return deps.speech(text, voice, lang, signal)
    }
    const audio = await stored.get(text, lang).catch(() => null)
    if (audio) return audio
    if (!deps.reachable()) throw missing()
    try {
      return await deps.speech(text, voice, lang, signal)
    } catch (e) {
      // A busy server is asked again (server.ts).
      const { status } = e as { status?: number }
      if (signal.aborted || status === 429 || status === 503) throw e
      throw missing()
    }
  }
}

/** The voices with that of the saved narration: it speaks all languages of the narration. */
export function withNarration(voices: Voice[], stored: Pick<Stored, 'voice' | 'voiceName' | 'langs'>): Voice[] {
  const id = SERVER_VOICE + stored.voice
  if (voices.some((v) => v.id === id)) return voices.map((v) => (v.id === id ? { ...v, server: [...new Set([...(v.server ?? []), ...stored.langs])] } : v))
  return [{ id, name: stored.voiceName, lang: stored.langs[0] ?? '', local: false, isDefault: false, server: stored.langs }, ...voices]
}
