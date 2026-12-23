// Browsers too old to run the app (the bundle needs Chrome 111 / Firefox 114) would only show a blank
// page. This file tells them why. Strict ES5 and DOM APIs of the Chrome 40 era only; it is copied as is.
// i18next cannot run in these browsers, so the strings live here.
(function () {
  'use strict'

  var APK = 'https://github.com/tsundoku-shelf/tsundoku-android/releases/latest/download/tsundoku_legacy_android.apk'
  var STRINGS = {
    en: {
      title: 'This browser is too old for Tsundoku',
      app: 'There is a separate app for older Android devices. It brings its own browser engine.',
      download: 'Download the app (about 80 MB)',
      steps: ['Open the downloaded file and install it.', 'If Android blocks it, allow apps from unknown sources in the settings under Security.', 'Open the app and enter this server address:'],
      update: 'Please update your browser or use a current one.'
    },
    de: {
      title: 'Dieser Browser ist zu alt für Tsundoku',
      app: 'Für ältere Android-Geräte gibt es eine eigene App. Sie bringt ihre eigene Browser-Engine mit.',
      download: 'App herunterladen (etwa 80 MB)',
      steps: ['Öffne die heruntergeladene Datei und installiere sie.', 'Falls Android das blockiert, erlaube in den Einstellungen unter „Sicherheit“ Apps aus unbekannten Quellen.', 'Öffne die App und gib diese Serveradresse ein:'],
      update: 'Bitte aktualisiere deinen Browser oder nutze einen aktuellen.'
    }
  }

  function element(parent, tag, text, style) {
    var el = document.createElement(tag)
    if (text) el.textContent = text
    var key
    for (key in style) el.style[key] = style[key]
    parent.appendChild(el)
    return el
  }

  // Same rule as isOldAndroid in src/pwa/userAgent.ts, plus Silk's desktop mode, which names no Android.
  function wantsApp(ua) {
    var version = /Android (\d+)/.exec(ua)
    if (version) return Number(version[1]) < 8
    return /Silk\//.test(ua) && !/Android/.test(ua)
  }

  function build() {
    var t = STRINGS[/^de/i.test(navigator.language || '') ? 'de' : 'en']
    var dark = document.documentElement.getAttribute('data-mode') === 'dark'
    var fg = dark ? '#f4f1ea' : '#1a1916'
    var bg = dark ? '#1a1916' : '#f7f5f0'
    var notice = element(document.body, 'div', '', {
      position: 'absolute', top: '0', left: '0', width: '100%', minHeight: '100%', boxSizing: 'border-box',
      padding: '32px 20px', zIndex: '1000', background: bg, color: fg,
      fontFamily: 'sans-serif', fontSize: '18px', lineHeight: '1.5', textAlign: 'left'
    })
    notice.id = 'old-browser'
    notice.lang = t === STRINGS.de ? 'de' : 'en'
    var box = element(notice, 'div', '', { maxWidth: '560px', margin: '0 auto' })
    element(box, 'h1', t.title, { fontSize: '26px', lineHeight: '1.25', margin: '0 0 16px', color: fg })
    if (!wantsApp(navigator.userAgent)) {
      element(box, 'p', t.update, {})
      return notice
    }
    element(box, 'p', t.app, {})
    var link = element(element(box, 'p', '', { margin: '24px 0' }), 'a', t.download, {
      display: 'inline-block', padding: '14px 22px', borderRadius: '6px', fontWeight: 'bold', textDecoration: 'none',
      background: fg, color: bg
    })
    link.href = APK
    var list = element(box, 'ol', '', { paddingLeft: '24px' })
    var i
    for (i = 0; i < t.steps.length; i++) element(list, 'li', t.steps[i], { marginBottom: '8px' })
    element(box, 'p', location.origin, { fontWeight: 'bold', wordBreak: 'break-all', paddingLeft: '24px' })
    return notice
  }

  function check() {
    var root = document.getElementById('root')
    // A modern browser with an empty page has a slow or failed download, not an old engine.
    if (!root || root.firstChild || Array.prototype.toSorted) return
    var notice = build()
    if (!window.MutationObserver) return
    var observer = new MutationObserver(function () {
      if (!root.firstChild) return
      observer.disconnect()
      document.body.removeChild(notice)
    })
    observer.observe(root, { childList: true })
  }

  window.addEventListener('load', function () {
    setTimeout(check, 2000)
  })
})()
