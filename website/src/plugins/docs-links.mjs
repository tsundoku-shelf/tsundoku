import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { defineMdastPlugin } from 'satteri'

const REPO_BLOB = 'https://github.com/tsundoku-shelf/tsundoku/blob/main/'
const DOCS_ROOT = path.resolve('..', 'docs')
const REPO_ROOT = path.resolve('..')

/**
 * Makes the plain GitHub Markdown in ../docs work as site pages:
 * - removes the first H1 (it is the page title)
 * - rewrites relative links to other docs (`reader.md#x`) to site routes
 * - rewrites links to files outside docs/ (e.g. ../README.md) to the GitHub blob view
 */
export function docsLinks({ base }) {
  const root = base.replace(/\/$/, '')
  return (factoryCtx) => {
    if (!factoryCtx.fileURL) return null
    const file = fileURLToPath(factoryCtx.fileURL)
    if (!file.startsWith(DOCS_ROOT + path.sep)) return null
    let seenH1 = false
    const rewrite = (url) => {
      if (!url || /^([a-z][a-z0-9+.-]*:|#|\/\/)/i.test(url)) return url
      const [target, hash = ''] = url.split(/(?=#)/)
      const abs = path.resolve(path.dirname(file), decodeURI(target))
      if (abs.startsWith(DOCS_ROOT + path.sep)) {
        const rel = path.relative(DOCS_ROOT, abs).split(path.sep).join('/')
        if (rel.startsWith('screenshots/')) return `${root}/${rel}`
        if (rel.endsWith('.md')) {
          const route = rel.slice(0, -3).replace(/(^|\/)index$/, '')
          return `${root}/${route ? route + '/' : ''}${hash}`
        }
        return REPO_BLOB + 'docs/' + rel + hash
      }
      if (abs.startsWith(REPO_ROOT + path.sep)) {
        return REPO_BLOB + path.relative(REPO_ROOT, abs).split(path.sep).join('/') + hash
      }
      return url
    }
    return defineMdastPlugin({
      name: 'tsundoku-docs-links',
      heading(node, ctx) {
        if (node.depth === 1 && !seenH1) {
          seenH1 = true
          ctx.removeNode(node)
        }
      },
      link(node, ctx) {
        const next = rewrite(node.url)
        if (next !== node.url) ctx.setProperty(node, 'url', next)
      },
      image(node, ctx) {
        const next = rewrite(node.url)
        const m = /^(.*-)paper(\.png)$/.exec(next)
        if (m) {
          // Paper/Ink pair: render both, CSS shows the one matching the site theme.
          const esc = (t) => String(t ?? '').replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;')
          const alt = esc(node.alt)
          ctx.replaceNode(node, {
            type: 'html',
            value: `<img class="shot-paper" src="${m[0]}" alt="${alt}" loading="lazy"><img class="shot-ink" src="${m[1]}ink${m[2]}" alt="${alt}" loading="lazy">`,
          })
        } else if (next !== node.url) ctx.setProperty(node, 'url', next)
      },
    })
  }
}
