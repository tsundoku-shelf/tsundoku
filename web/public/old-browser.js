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
      download: 'Download the app',
      meta: 'Tsundoku Legacy · about 80 MB',
      steps: ['Open the downloaded file and install it.', 'If Android blocks it, allow apps from unknown sources in the settings under Security.', 'Open the app and enter this server address:'],
      update: 'Please update your browser or use a current one.'
    },
    de: {
      title: 'Dieser Browser ist zu alt für Tsundoku',
      app: 'Für ältere Android-Geräte gibt es eine eigene App. Sie bringt ihre eigene Browser-Engine mit.',
      download: 'App herunterladen',
      meta: 'Tsundoku Legacy · etwa 80 MB',
      steps: ['Öffne die heruntergeladene Datei und installiere sie.', 'Falls Android das blockiert, erlaube in den Einstellungen unter „Sicherheit“ Apps aus unbekannten Quellen.', 'Öffne die App und gib diese Serveradresse ein:'],
      update: 'Bitte aktualisiere deinen Browser oder nutze einen aktuellen.'
    }
  }

  // Spine classes of the shelf, as on the phone login page: placement and colour.
  var BOOKS = ['b1 ob-c1', 'b2 ob-c2', 'b3 ob-c3', 'b4 ob-c4', 'b5 ob-c6', 'b6 ob-c7', 'lean ob-c8', 'p1 ob-c3', 'p2 ob-c8', 'p3 ob-c4', 'p4 ob-c2']

  function element(parent, tag, className, text) {
    var el = document.createElement(tag)
    if (className) el.className = className
    if (text) el.textContent = text
    parent.appendChild(el)
    return el
  }

  // Same rule as isOldAndroid in src/pwa/userAgent.ts, plus Silk's desktop mode, which names no Android.
  function wantsApp(ua) {
    var version = /Android (\d+)/.exec(ua)
    if (version) return Number(version[1]) < 8
    return /Silk\//.test(ua) && !/Android/.test(ua)
  }

  function scene(notice) {
    var band = element(notice, 'div', 'ob-scene')
    var logo = element(band, 'div', 'ob-logo')
    element(logo, 'span', 'ob-word', 'Tsundoku')
    logo.appendChild(document.createTextNode(' '))
    element(logo, 'span', 'ob-kanji', '積ん読').lang = 'ja'
    var shelf = element(band, 'div', 'ob-shelf')
    shelf.setAttribute('aria-hidden', 'true')
    var row = element(shelf, 'div', 'ob-row')
    var i, parts, book
    for (i = 0; i < BOOKS.length; i++) {
      parts = BOOKS[i].split(' ')
      book = element(row, 'div', 'ob-b ob-' + parts[0] + (parts[0].charAt(0) === 'p' ? ' ob-pile' : ''))
      element(book, 'div', 'ob-sp ' + parts[1])
    }
    element(shelf, 'div', 'ob-board')
  }

  function build() {
    var t = STRINGS[/^de/i.test(navigator.language || '') ? 'de' : 'en']
    var html = document.documentElement
    var notice = document.createElement('div')
    notice.id = 'old-browser'
    notice.className = (html.getAttribute('data-theme') === 'tusche' ? 'ob-tusche' : 'ob-papier') +
      (html.getAttribute('data-mode') === 'dark' ? ' ob-dark' : '')
    notice.lang = t === STRINGS.de ? 'de' : 'en'
    scene(notice)
    var main = element(notice, 'div', 'ob-main')
    element(main, 'div', 'ob-grip')
    var column = element(main, 'div', 'ob-column')
    element(column, 'h1', 'ob-title', t.title)
    if (!wantsApp(navigator.userAgent)) {
      element(column, 'p', 'ob-sub', t.update)
      return notice
    }
    element(column, 'p', 'ob-sub', t.app)
    var link = element(column, 'a', 'ob-btn')
    link.href = APK
    element(link, 'span', 'ob-label', t.download)
    link.appendChild(document.createTextNode(' ')) // keeps the words apart without the styles
    element(link, 'span', 'ob-meta', t.meta)
    var list = element(column, 'ol', 'ob-steps')
    var i, step
    for (i = 0; i < t.steps.length; i++) {
      step = element(list, 'li', 'ob-step', t.steps[i])
      step.setAttribute('data-step', i + 1) // the number in the badge
    }
    element(step, 'div', 'ob-address', location.origin)
    return notice
  }

  // Shows the notice once its styles have arrived; without them it is still readable.
  function show(root) {
    var shown = false
    function append() {
      if (shown || root.firstChild) return
      shown = true
      var notice = build()
      document.body.appendChild(notice)
      if (!window.MutationObserver) return
      var observer = new MutationObserver(function () {
        if (!root.firstChild) return
        observer.disconnect()
        document.body.removeChild(notice)
      })
      observer.observe(root, { childList: true })
    }
    var link = document.createElement('link')
    link.rel = 'stylesheet'
    link.href = '/old-browser.css'
    link.onload = append
    link.onerror = append
    document.head.appendChild(link)
    // Very old WebKit fires neither event for stylesheets.
    setTimeout(append, 5000)
  }

  function check() {
    var root = document.getElementById('root')
    // A modern browser with an empty page has a slow or failed download, not an old engine.
    if (!root || root.firstChild || Array.prototype.toSorted) return
    show(root)
  }

  window.addEventListener('load', function () {
    setTimeout(check, 2000)
  })
})()
