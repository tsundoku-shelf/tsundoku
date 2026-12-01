import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api, setUnauthorizedHandler, type AuthStatus, type Role } from './api'

const rank: Record<Role, number> = { reader: 1, librarian: 2, admin: 3 }

export function atLeast(role: Role | undefined, min: Role) {
  return role !== undefined && rank[role] >= rank[min]
}

/** The auth state from the server: whether setup is needed and who is signed in. */
export function useAuth() {
  const qc = useQueryClient()
  useEffect(() => {
    setUnauthorizedHandler(() => qc.invalidateQueries({ queryKey: ['auth'] }))
  }, [qc])
  return useQuery({
    queryKey: ['auth'],
    queryFn: () => api<AuthStatus>('GET', '/auth/status'),
    staleTime: 60_000,
  })
}

/** Refetches the auth state and drops all cached data of the previous user. */
export function useResetSession() {
  const qc = useQueryClient()
  return async () => {
    qc.removeQueries({ predicate: (q) => q.queryKey[0] !== 'auth' })
    await qc.invalidateQueries({ queryKey: ['auth'] })
  }
}
