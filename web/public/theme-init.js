// Apply the last used theme and colour mode before the first paint (see src/themes).
// Kept as a separate file so script-src can stay 'self' without 'unsafe-inline'.
try {
  var d = document.documentElement
  var t = localStorage.getItem('tsundoku.theme')
  if (t && /^[a-z0-9-]+$/.test(t)) d.dataset.theme = t
  var m = localStorage.getItem('tsundoku.mode')
  var dark = m === 'dark' || (m !== 'light' && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches)
  if (dark) d.dataset.mode = 'dark'
  // Header colours of the two themes, so the browser bar matches before the app styles load. Tusche has a
  // dark header in light mode too.
  var meta = document.querySelector('meta[name="theme-color"]')
  if (meta) meta.content = t === 'tusche' ? (dark ? '#000000' : '#111111') : dark ? '#1a1916' : '#f7f5f0'
} catch (e) {}
