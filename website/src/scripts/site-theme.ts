// Paper/Ink switcher: sets data-site-theme on <html>, persists it, crossfades the change.
const KEY = 'tsundoku.site-theme'
const root = document.documentElement

function current(): string {
  return root.dataset.siteTheme === 'tusche' ? 'tusche' : 'papier'
}

function sync() {
  const cur = current()
  document.querySelectorAll<HTMLElement>('[data-site-theme-set]').forEach((b) => {
    b.setAttribute('aria-checked', String(b.dataset.siteThemeSet === cur))
  })
}

function apply(theme: string) {
  if (theme === current()) return
  const set = () => {
    root.dataset.siteTheme = theme
    try {
      localStorage.setItem(KEY, theme)
    } catch {}
    sync()
  }
  const reduce = matchMedia('(prefers-reduced-motion: reduce)').matches
  const doc = document as Document & { startViewTransition?: (cb: () => void) => unknown }
  if (!reduce && doc.startViewTransition) {
    doc.startViewTransition(set)
  } else if (!reduce) {
    root.classList.add('theme-fading')
    set()
    setTimeout(() => root.classList.remove('theme-fading'), 450)
  } else {
    set()
  }
}

document.addEventListener('click', (e) => {
  const b = (e.target as Element | null)?.closest<HTMLElement>('[data-site-theme-set]')
  if (b?.dataset.siteThemeSet) apply(b.dataset.siteThemeSet)
})
window.addEventListener('storage', (e) => {
  if (e.key === KEY && (e.newValue === 'tusche' || e.newValue === 'papier')) {
    root.dataset.siteTheme = e.newValue
    sync()
  }
})
sync()
