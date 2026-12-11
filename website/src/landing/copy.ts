export type Lang = 'en' | 'de'

export interface Feature {
  icon: 'library' | 'book' | 'wand' | 'device' | 'shield'
  title: string
  text: string
  points: string[]
  links: { slug: string; label: string }[]
}

export interface Copy {
  htmlLang: string
  title: string
  description: string
  heroKicker: string
  heroTitle: string
  heroSub: string
  getStarted: string
  github: string
  themeHint: string
  shelfLabel: string
  showcaseTitle: string
  showcaseText: string
  frameAlt: { papier: string; tusche: string }
  shots: { key: string; caption: string; alt: string }[]
  featuresTitle: string
  featuresText: string
  features: Feature[]
  quickTitle: string
  quickText: string
  quickAfter: string
  copy: string
  copied: string
  readMore: string
  footerLicense: string
  footerDocs: string
  sponsorTitle: string
  sponsorText: string
  sponsorLabel: string
  footerLinks: { label: string; slug?: string; href?: string }[]
  tsundokuNote: string
}

const compose = `services:
  tsundoku:
    image: ghcr.io/tsundoku-shelf/tsundoku:latest
    container_name: tsundoku
    ports:
      - "8080:8080"
    volumes:
      - ./data:/data                  # database, secret.key, covers, cache (back up together)
      - /path/to/library:/library     # your books, manga and comics
      - /path/to/downloads:/downloads # where your download client puts finished files
    restart: unless-stopped`

export const composeSnippet = compose

export const copy: Record<Lang, Copy> = {
  en: {
    htmlLang: 'en',
    title: 'Tsundoku, a self-hosted library for books, manga and comics',
    description:
      'Tsundoku is a self-hosted library and reader for books, manga and comics. One Go binary, one SQLite file, a PWA reader, Kobo sync and OPDS.',
    heroKicker: '積ん読 · tsundoku, noun: buying books and letting them pile up unread',
    heroTitle: 'Your pile of unread books, finally on a shelf.',
    heroSub:
      'A self-hosted library and reader for books, manga and comics. One binary, one SQLite file, no other services.',
    getStarted: 'Get started',
    github: 'GitHub',
    themeHint: 'Two looks, one app. Try it:',
    shelfLabel: 'A bookshelf with twelve book spines',
    showcaseTitle: 'A library that looks like one',
    showcaseText:
      'Shelves with spines and covers, series with volumes, authors with portraits. Pick Paper for the quiet reading room or Ink for the comic shop, each in light or dark.',
    frameAlt: {
      papier: 'The Tsundoku library in the Paper theme',
      tusche: 'The Tsundoku library in the Ink theme',
    },
    shots: [
      { key: 'series', caption: 'Series and volumes', alt: 'A series page' },
      { key: 'book', caption: 'Book details', alt: 'A book page' },
      { key: 'readerBook', caption: 'The book reader', alt: 'The EPUB reader' },
      { key: 'readerComic', caption: 'The comic reader', alt: 'The comic reader' },
      { key: 'shelfComics', caption: 'Comics shelf', alt: 'The comics shelf' },
      { key: 'phone', caption: 'On a phone', alt: 'The library on a phone' },
    ],
    featuresTitle: 'Everything a collection needs',
    featuresText: 'From scanning a folder to reading on the train, without handing your files to anyone.',
    features: [
      {
        icon: 'library',
        title: 'Library',
        text: 'Point it at your folders and your collection appears as bookshelves. Nothing is moved.',
        points: ['EPUB, PDF, MOBI, CBZ, CBR, CB7', 'Full-text search and author pages', 'Metadata also lives in NFO files'],
        links: [
          { slug: 'library', label: 'Shelves' },
          { slug: 'scanning', label: 'Scanning' },
          { slug: 'search', label: 'Search' },
        ],
      },
      {
        icon: 'book',
        title: 'Reading',
        text: 'A reader that feels like a book, in the browser and as an installable app.',
        points: ['Books, manga and comics, RTL and webtoon', 'Offline dictionary and word hints', 'Save books for the train, offline'],
        links: [
          { slug: 'reader', label: 'Reader' },
          { slug: 'offline', label: 'Offline' },
          { slug: 'dictionary', label: 'Dictionary' },
        ],
      },
      {
        icon: 'wand',
        title: 'Managing',
        text: 'Metadata, formats and new books take care of themselves, with a preview before anything changes.',
        points: ['A dozen metadata providers, merged', 'One target format per library', 'Requests through Prowlarr and your download client'],
        links: [
          { slug: 'metadata', label: 'Metadata' },
          { slug: 'conversion', label: 'Conversion' },
          { slug: 'requests', label: 'Requests' },
        ],
      },
      {
        icon: 'device',
        title: 'Devices',
        text: 'Your e-reader and your reading apps already know how to talk to it.',
        points: ['Kobo sync with progress both ways', 'OPDS catalog with page streaming', 'Phone layout that feels native'],
        links: [
          { slug: 'kobo', label: 'Kobo' },
          { slug: 'opds', label: 'OPDS' },
          { slug: 'phone-layout', label: 'Phone layout' },
        ],
      },
      {
        icon: 'shield',
        title: 'Accounts and security',
        text: 'Multiple users, sensible defaults, and sign-in the way you already do it.',
        points: ['Passkeys, TOTP and recovery codes', 'Single sign-on with OpenID Connect', 'App passwords for Kobo and OPDS'],
        links: [{ slug: 'authentication', label: 'Authentication' }],
      },
    ],
    quickTitle: 'Running in two minutes',
    quickText: 'You need Docker with Compose. Save this as docker-compose.yml and adjust the two paths.',
    quickAfter:
      'Then run `docker compose up -d`, read the one-time setup token from `docker logs tsundoku`, open `http://localhost:8080` and create the admin account.',
    copy: 'Copy',
    copied: 'Copied',
    readMore: 'Read more',
    footerLicense: 'Free software under the AGPL-3.0.',
    footerDocs: 'Documentation',
    sponsorTitle: 'Enjoying Tsundoku?',
    sponsorText: 'Tsundoku is free and built in spare time. If it keeps your pile in order, you can buy me a coffee.',
    sponsorLabel: 'Sponsor',
    footerLinks: [
      { label: 'Admin guide', slug: 'admin' },
      { label: 'User guide', slug: 'user' },
      { label: 'Reference', slug: 'reader' },
      { label: 'GitHub', href: 'https://github.com/tsundoku-shelf/tsundoku' },
      { label: 'Sponsor', href: 'https://ko-fi.com/jeansy91' },
    ],
    tsundokuNote: 'The demo library consists only of public-domain works.',
  },
  de: {
    htmlLang: 'de',
    title: 'Tsundoku, die selbst gehostete Bibliothek für Bücher, Manga und Comics',
    description:
      'Tsundoku ist eine selbst gehostete Bibliothek mit Reader für Bücher, Manga und Comics. Eine Go-Binary, eine SQLite-Datei, PWA-Reader, Kobo-Sync und OPDS.',
    heroKicker: '積ん読 · Tsundoku: Bücher kaufen und ungelesen stapeln',
    heroTitle: 'Dein Stapel ungelesener Bücher, endlich im Regal.',
    heroSub:
      'Die selbst gehostete Bibliothek mit Reader für Bücher, Manga und Comics. Eine Binary, eine SQLite-Datei, sonst nichts.',
    getStarted: 'Loslegen',
    github: 'GitHub',
    themeHint: 'Zwei Looks, eine App. Probier es aus:',
    shelfLabel: 'Ein Bücherregal mit zwölf Buchrücken',
    showcaseTitle: 'Eine Bibliothek, die auch so aussieht',
    showcaseText:
      'Regale mit Buchrücken und Covern, Reihen mit Bänden, Autoren mit Porträt. Wähle Papier für das ruhige Lesezimmer oder Tusche für den Comicladen, jeweils hell oder dunkel.',
    frameAlt: {
      papier: 'Die Tsundoku-Bibliothek im Design Papier',
      tusche: 'Die Tsundoku-Bibliothek im Design Tusche',
    },
    shots: [
      { key: 'series', caption: 'Reihen und Bände', alt: 'Eine Reihenseite' },
      { key: 'book', caption: 'Buchdetails', alt: 'Eine Buchseite' },
      { key: 'readerBook', caption: 'Der Buch-Reader', alt: 'Der EPUB-Reader' },
      { key: 'readerComic', caption: 'Der Comic-Reader', alt: 'Der Comic-Reader' },
      { key: 'shelfComics', caption: 'Comic-Regal', alt: 'Das Comic-Regal' },
      { key: 'phone', caption: 'Auf dem Handy', alt: 'Die Bibliothek auf dem Smartphone' },
    ],
    featuresTitle: 'Alles, was eine Sammlung braucht',
    featuresText: 'Vom Ordner-Scan bis zum Lesen in der Bahn, ohne deine Dateien aus der Hand zu geben.',
    features: [
      {
        icon: 'library',
        title: 'Bibliothek',
        text: 'Zeig auf deine Ordner, und deine Sammlung steht als Bücherregal da. Nichts wird verschoben.',
        points: ['EPUB, PDF, MOBI, CBZ, CBR, CB7', 'Volltextsuche und Autorenseiten', 'Metadaten liegen auch in NFO-Dateien'],
        links: [
          { slug: 'library', label: 'Regale' },
          { slug: 'scanning', label: 'Scannen' },
          { slug: 'search', label: 'Suche' },
        ],
      },
      {
        icon: 'book',
        title: 'Lesen',
        text: 'Ein Reader, der sich wie ein Buch anfühlt: im Browser und als installierbare App.',
        points: ['Bücher, Manga und Comics, auch RTL und Webtoon', 'Offline-Wörterbuch mit Worthilfen', 'Bücher offline für unterwegs speichern'],
        links: [
          { slug: 'reader', label: 'Reader' },
          { slug: 'offline', label: 'Offline' },
          { slug: 'dictionary', label: 'Wörterbuch' },
        ],
      },
      {
        icon: 'wand',
        title: 'Verwalten',
        text: 'Metadaten, Formate und neue Bücher erledigen sich fast von selbst, mit Vorschau vor jeder Änderung.',
        points: ['Ein Dutzend Metadatenquellen, zusammengeführt', 'Ein Zielformat pro Bibliothek', 'Anfragen über Prowlarr und deinen Download-Client'],
        links: [
          { slug: 'metadata', label: 'Metadaten' },
          { slug: 'conversion', label: 'Konvertierung' },
          { slug: 'requests', label: 'Anfragen' },
        ],
      },
      {
        icon: 'device',
        title: 'Geräte',
        text: 'Dein E-Reader und deine Lese-Apps sprechen schon mit Tsundoku.',
        points: ['Kobo-Sync mit Lesefortschritt in beide Richtungen', 'OPDS-Katalog mit Seiten-Streaming', 'Handy-Layout, das sich nativ anfühlt'],
        links: [
          { slug: 'kobo', label: 'Kobo' },
          { slug: 'opds', label: 'OPDS' },
          { slug: 'phone-layout', label: 'Handy-Layout' },
        ],
      },
      {
        icon: 'shield',
        title: 'Konten und Sicherheit',
        text: 'Mehrere Nutzer, sinnvolle Voreinstellungen und Anmeldung so, wie du es gewohnt bist.',
        points: ['Passkeys, TOTP und Wiederherstellungscodes', 'Single Sign-on über OpenID Connect', 'App-Passwörter für Kobo und OPDS'],
        links: [{ slug: 'authentication', label: 'Authentifizierung' }],
      },
    ],
    quickTitle: 'In zwei Minuten am Laufen',
    quickText: 'Du brauchst Docker mit Compose. Speichere dies als docker-compose.yml und passe die beiden Pfade an.',
    quickAfter:
      'Dann `docker compose up -d` starten, den einmaligen Setup-Token aus `docker logs tsundoku` lesen, `http://localhost:8080` öffnen und das Admin-Konto anlegen.',
    copy: 'Kopieren',
    copied: 'Kopiert',
    readMore: 'Mehr lesen',
    footerLicense: 'Freie Software unter der AGPL-3.0.',
    footerDocs: 'Dokumentation',
    sponsorTitle: 'Gefällt dir Tsundoku?',
    sponsorText: 'Tsundoku ist kostenlos und entsteht in der Freizeit. Wenn es deinen Stapel in Ordnung hält, spendier mir gern einen Kaffee.',
    sponsorLabel: 'Unterstützen',
    footerLinks: [
      { label: 'Admin-Handbuch', slug: 'admin' },
      { label: 'Benutzerhandbuch', slug: 'user' },
      { label: 'Referenz', slug: 'reader' },
      { label: 'GitHub', href: 'https://github.com/tsundoku-shelf/tsundoku' },
      { label: 'Unterstützen', href: 'https://ko-fi.com/jeansy91' },
    ],
    tsundokuNote: 'Die Demo-Bibliothek besteht nur aus gemeinfreien Werken.',
  },
}
