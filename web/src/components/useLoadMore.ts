import { useEffect, useRef } from 'react'

/** Calls `load` whenever the returned sentinel element scrolls into (or stays in) view. */
export function useLoadMore(load: () => void, enabled: boolean) {
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const el = ref.current
    if (!el || !enabled) return
    const io = new IntersectionObserver((entries) => entries.some((e) => e.isIntersecting) && load(), { rootMargin: '400px' })
    io.observe(el)
    return () => io.disconnect()
  }, [load, enabled])
  return ref
}
