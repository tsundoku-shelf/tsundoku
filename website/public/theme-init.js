// Runs before first paint (loaded synchronously from <head>): applies the stored Starlight
// colour mode and the Paper/Ink site theme. External file so no inline script is needed.
try {
  var d = document.documentElement
  var st = localStorage.getItem('starlight-theme')
  var mode = st || (window.matchMedia('(prefers-color-scheme: light)').matches ? 'light' : 'dark')
  d.dataset.theme = mode === 'light' ? 'light' : 'dark'
  var t = localStorage.getItem('tsundoku.site-theme')
  d.dataset.siteTheme = t === 'tusche' ? 'tusche' : 'papier'
} catch (e) {
  document.documentElement.dataset.siteTheme = 'papier'
}
