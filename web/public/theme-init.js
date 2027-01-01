// Apply the last used theme and colour mode before the first paint (see src/themes).
// Kept as a separate file so script-src can stay 'self' without 'unsafe-inline'.
try {
  var d = document.documentElement
  var t = localStorage.getItem('tsundoku.theme')
  // Colour variants of Ink (see src/themes/variants.ts): data-theme stays "tusche", data-palette picks the colours.
  var p = t === 'tusche-dots' ? 'dots' : t === 'tusche-woodcut' ? 'woodcut' : ''
  if (p) t = 'tusche'
  if (t && /^[a-z0-9-]+$/.test(t)) d.dataset.theme = t
  if (p) d.setAttribute('data-palette', p)
  var m = localStorage.getItem('tsundoku.mode')
  var dark = m === 'dark' || (m !== 'light' && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches)
  if (dark) d.dataset.mode = 'dark'
  // Header colours of the themes, so the browser bar matches before the app styles load. Tusche has a
  // dark header in light mode too; the woodcut variant has an indigo one.
  var meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.content = p === 'woodcut' ? (dark ? '#0f1420' : '#1f2d4d') : t === 'tusche' ? (dark ? '#000000' : '#111111') : dark ? '#1a1916' : '#f7f5f0'
} catch (e) {}
