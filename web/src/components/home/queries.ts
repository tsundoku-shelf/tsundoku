import { useQuery } from '@tanstack/react-query'
import { api } from '../../api/client'

export type HomeVolumes = {
  upcoming: { series_id: number; title: string; cover_url: string; number: number; date: string; volume_title?: string }[]
  almost: { series_id: number; title: string; cover_url: string; have: number; total: number; missing: number[] }[]
}

/** Shared by "Almost complete" and "Coming soon". */
export function useHomeVolumes() {
  return useQuery({ queryKey: ['home', 'volumes'], queryFn: () => api<HomeVolumes>('GET', '/home/volumes') })
}
