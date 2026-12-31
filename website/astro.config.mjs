import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { cpSync, existsSync, readFileSync } from 'node:fs'
import { defineConfig } from 'astro/config'
import starlight from '@astrojs/starlight'
import { satteri } from '@astrojs/markdown-satteri'
import { externalizeScripts } from './src/plugins/externalize-scripts.mjs'
import { docsLinks } from './src/plugins/docs-links.mjs'

// Both can be overridden for a custom domain, e.g. SITE_URL=https://tsundoku.example BASE_PATH=/
const site = process.env.SITE_URL || 'https://tsundoku-shelf.github.io'
const rawBase = process.env.BASE_PATH ?? '/tsundoku'
const base = rawBase === '/' || rawBase === '' ? '/' : '/' + rawBase.replace(/^\/+|\/+$/g, '')

// Serves ../docs/screenshots at <base>/screenshots/ (dev) and copies them into dist (build).
const screenshotsDir = fileURLToPath(new URL('../docs/screenshots', import.meta.url))
const screenshots = {
  name: 'tsundoku-screenshots',
  hooks: {
    'astro:server:setup': ({ server }) => {
      const prefix = (base === '/' ? '' : base) + '/screenshots/'
      server.middlewares.use((req, res, next) => {
        const url = (req.url || '').split('?')[0]
        if (!url.startsWith(prefix)) return next()
        const f = path.join(screenshotsDir, path.basename(decodeURI(url)))
        if (!existsSync(f)) return next()
        res.setHeader('Content-Type', 'image/png')
        res.end(readFileSync(f))
      })
    },
    'astro:build:done': ({ dir }) => {
      cpSync(screenshotsDir, path.join(fileURLToPath(dir), 'screenshots'), { recursive: true })
    },
  },
}

const reference = [
  'authentication',
  'conversion',
  'dictionary',
  'kobo',
  'library',
  'metadata',
  'nfo',
  'offline',
  'opds',
  'phone-layout',
  'reader',
  'requests',
  'scanning',
  'search',
  'speech',
  'themes',
]

export default defineConfig({
  site,
  base,
  trailingSlash: 'always',
  build: { inlineStylesheets: 'never' },
  vite: { build: { assetsInlineLimit: 0 } },
  markdown: { processor: satteri({ mdastPlugins: [docsLinks({ base })] }) },
  integrations: [
    screenshots,
    externalizeScripts(),
    starlight({
      title: 'Tsundoku',
      description: 'A self-hosted library and reader for books, manga and comics.',
      logo: { src: './public/favicon.svg', alt: '' },
      favicon: '/favicon.svg',
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/tsundoku-shelf/tsundoku' }],
      pagination: false,
      defaultLocale: 'root',
      // Add a `de` entry here (and docs/de/) to enable German later.
      locales: {
        root: { label: 'English', lang: 'en' },
        de: { label: 'Deutsch', lang: 'de' },
      },
      customCss: [
        '@fontsource-variable/inter',
        '@fontsource-variable/newsreader',
        '@fontsource-variable/space-grotesk',
        './src/styles/themes.css',
        './src/styles/menu.css',
        './src/styles/landing.css',
      ],
      components: {
        Footer: './src/components/Footer.astro',
        LanguageSelect: './src/components/LanguageSelect.astro',
        SocialIcons: './src/components/SocialIcons.astro',
        ThemeProvider: './src/components/ThemeProvider.astro',
        ThemeSelect: './src/components/ThemeSelect.astro',
      },
      head: [
        { tag: 'meta', attrs: { property: 'og:image', content: new URL(base.replace(/\/$/, '') + '/og.png', site).href } },
        { tag: 'meta', attrs: { name: 'twitter:card', content: 'summary_large_image' } },
      ],
      sidebar: [
        { label: 'Admin guide', translations: { de: 'Admin-Handbuch' }, items: [
          { slug: 'admin', label: 'Overview', translations: { de: 'Übersicht' } },
          { slug: 'admin/installation' },
          { slug: 'admin/reverse-proxy' },
          { slug: 'admin/configuration' },
          { slug: 'admin/first-steps' },
          { slug: 'admin/users' },
          { slug: 'admin/sign-in' },
          { slug: 'admin/metadata' },
          { slug: 'admin/conversion' },
          { slug: 'admin/requests' },
          { slug: 'admin/read-aloud' },
          { slug: 'admin/devices' },
          { slug: 'admin/android-app' },
          { slug: 'admin/backup-and-updates' },
          { slug: 'admin/release-notes' },
          { slug: 'admin/troubleshooting' },
        ] },
        { label: 'User guide', translations: { de: 'Benutzerhandbuch' }, items: [
          { slug: 'user', label: 'Overview', translations: { de: 'Übersicht' } },
          { slug: 'user/getting-started' },
          { slug: 'user/library' },
          { slug: 'user/reading' },
          { slug: 'user/reader-settings' },
          { slug: 'user/dictionary' },
          { slug: 'user/offline' },
          { slug: 'user/android-app' },
          { slug: 'user/requests' },
          { slug: 'user/account' },
          { slug: 'user/e-readers' },
        ] },
        { label: 'Reference', translations: { de: 'Referenz' }, items: reference.map((slug) => ({ slug })) },
      ],
    }),
  ],
})
