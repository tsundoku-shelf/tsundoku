// A book read aloud ahead of time: made on the server from the passages (`sentences`) the browser sends.
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { BookSentence } from '../reader/book/speech/bookSentences'
import { api } from './client'
import type { ServerVoices } from '../reader/book/speech/server'

export type NarrationStatus = 'queued' | 'running' | 'stopped' | 'done' | 'failed'

export type Narration = {
  status: NarrationStatus
  /** Of the audio, as in its index; "" unless done. */
  version: string
  voice: string
  voice_name: string
  langs: string[]
  total: number
  done: number
  bytes: number
  /** The whole book, extrapolated. */
  estimated_bytes: number
  eta_seconds: number | null
  waiting: '' | 'listener' | 'service'
  error: '' | 'disk' | 'service' | 'voice' | 'failed'
  updated_at: string
}

export type NarrationState = {
  narration: Narration | null
  /** A librarian and a voice service is set up; deleting needs only the role. */
  can_manage: boolean
}

export const narrationKey = (bookId: number) => ['narration', bookId] as const
export const isActive = (n: Narration | null | undefined) => n?.status === 'queued' || n?.status === 'running'

/** Polled while the server works; react-query pauses that while the page is hidden. */
export const useNarration = (bookId: number, enabled: boolean) =>
  useQuery({
    queryKey: narrationKey(bookId),
    queryFn: () => api<NarrationState>('GET', `/books/${bookId}/narration`),
    enabled,
    refetchInterval: (q) => (isActive(q.state.data?.narration) ? 3000 : false),
  })

/** The voices of the server for a language. */
export const useNarrationVoices = (lang: string, enabled: boolean) =>
  useQuery({
    queryKey: ['speech', 'voices', lang],
    queryFn: () => api<ServerVoices>('GET', `/speech?lang=${encodeURIComponent(lang)}`),
    enabled,
    // It may just be starting.
    refetchInterval: (q) => (q.state.data?.configured && !q.state.data.available ? 5000 : false),
  })

export function useNarrationActions(bookId: number) {
  const qc = useQueryClient()
  const set = (s: NarrationState) => qc.setQueryData(narrationKey(bookId), s)
  return {
    start: useMutation({
      mutationFn: (body: { voice: string; lang: string; sentences: BookSentence[] }) => api<NarrationState>('POST', `/books/${bookId}/narration`, body),
      onSuccess: set,
      // Somebody else may have started it meanwhile.
      onError: () => void qc.invalidateQueries({ queryKey: narrationKey(bookId) }),
    }),
    stop: useMutation({ mutationFn: () => api<NarrationState>('POST', `/books/${bookId}/narration/stop`), onSuccess: set }),
    remove: useMutation({
      mutationFn: () => api('DELETE', `/books/${bookId}/narration`),
      onSuccess: () => void qc.invalidateQueries({ queryKey: narrationKey(bookId) }),
    }),
  }
}
