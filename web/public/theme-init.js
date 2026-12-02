// Apply the last used theme before the first paint (see src/themes).
// Kept as a separate file so script-src can stay 'self' without 'unsafe-inline'.
try {
  var t = localStorage.getItem('tsundoku.theme')
  if (t && /^[a-z0-9-]+$/.test(t)) document.documentElement.dataset.theme = t
} catch (e) {}
