import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect } from 'react'
import { api, ApiError, setUnauthorizedHandler } from './api/client'
import type { AuthStatus, Role, User } from './api/account'
import { applyColorMode, applyTheme } from './themes'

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
    // Asked even without a connection (it fails at once): the app then starts as the offline shell.
    networkMode: 'always',
    // A failed first request is not repeated by every component that reads the state (the offline shell would flicker).
    retryOnMount: false,
    retry: (n, err) => navigator.onLine && n < 2 && !(err instanceof ApiError && err.status < 500),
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

/** Changes the signed-in user's theme: applied at once, saved on the server, rolled back on failure. */
export function useSetTheme() {
  const qc = useQueryClient()
  const patch = (fn: (u: User) => User) =>
    qc.setQueryData<AuthStatus>(['auth'], (s) => (s?.user ? { ...s, user: fn(s.user) } : s))
  return useMutation({
    mutationFn: (theme: string) => api<{ user: User }>('PATCH', '/auth/me', { theme }),
    onMutate: async (theme) => {
      await qc.cancelQueries({ queryKey: ['auth'] })
      const previous = qc.getQueryData<AuthStatus>(['auth'])?.user?.theme
      applyTheme(theme)
      patch((u) => ({ ...u, theme }))
      return { previous }
    },
    onError: (_err, _theme, ctx) => {
      if (ctx?.previous) {
        applyTheme(ctx.previous)
        patch((u) => ({ ...u, theme: ctx.previous! }))
      }
    },
    onSuccess: ({ user }) => patch(() => user),
  })
}

/** Changes the signed-in user's light/dark/system preference, with the same optimistic update as the theme. */
export function useSetColorMode() {
  const qc = useQueryClient()
  const patch = (fn: (u: User) => User) =>
    qc.setQueryData<AuthStatus>(['auth'], (s) => (s?.user ? { ...s, user: fn(s.user) } : s))
  return useMutation({
    mutationFn: (color_mode: User['color_mode']) => api<{ user: User }>('PATCH', '/auth/me', { color_mode }),
    onMutate: async (color_mode) => {
      await qc.cancelQueries({ queryKey: ['auth'] })
      const previous = qc.getQueryData<AuthStatus>(['auth'])?.user?.color_mode
      applyColorMode(color_mode)
      patch((u) => ({ ...u, color_mode }))
      return { previous }
    },
    onError: (_err, _mode, ctx) => {
      if (ctx?.previous) {
        applyColorMode(ctx.previous)
        patch((u) => ({ ...u, color_mode: ctx.previous! }))
      }
    },
    onSuccess: ({ user }) => patch(() => user),
  })
}

/** Changes which sections of the home page are hidden, with the same optimistic update as the theme. */
export function useSetHomeHidden() {
  const qc = useQueryClient()
  const patch = (fn: (u: User) => User) =>
    qc.setQueryData<AuthStatus>(['auth'], (s) => (s?.user ? { ...s, user: fn(s.user) } : s))
  const mutationKey = ['home-hidden']
  // Quick switching: only the answer to the last change may replace what is shown.
  const last = () => qc.isMutating({ mutationKey }) === 1
  return useMutation({
    mutationKey,
    // One request after the other, so the server ends up with the latest list.
    scope: { id: 'home-hidden' },
    mutationFn: (home_hidden: string[]) => api<{ user: User }>('PATCH', '/auth/me', { home_hidden }),
    onMutate: async (home_hidden) => {
      await qc.cancelQueries({ queryKey: ['auth'] })
      const previous = qc.getQueryData<AuthStatus>(['auth'])?.user?.home_hidden
      patch((u) => ({ ...u, home_hidden }))
      return { previous }
    },
    onError: (_err, _hidden, ctx) => {
      if (ctx?.previous) patch((u) => ({ ...u, home_hidden: ctx.previous! }))
      void qc.invalidateQueries({ queryKey: ['auth'] })
    },
    onSuccess: ({ user }) => {
      if (last()) patch(() => user)
    },
  })
}
