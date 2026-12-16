// Sanitizer for the documents of a book (XHTML, HTML, SVG, CSS) before they are shown in the reader.
//
// The reader renders books in an iframe with `allow-same-origin allow-scripts` (foliate-js needs
// `allow-scripts` because of a WebKit bug, see paginator.js). Only the CSP (script-src 'self') keeps
// the scripts of a book from running. This module is the second line of defence: it removes active
// content so that a crafted EPUB stays harmless even if the CSP is missing or weakened. It does not
// rely on inline scripts or handlers and needs no CSP change.
//
// It is wired to foliate-js' `transformTarget` 'data' event in open.ts. The event fires for every
// resource after foliate has replaced the relative references by blob: URLs, so those (and
// relative references in general) are left alone.

const XHTML = 'application/xhtml+xml'
const HTML = 'text/html'
const SVG = 'image/svg+xml'
const CSS = 'text/css'

/** Elements that are removed with their whole content. */
const REMOVED_ELEMENTS = new Set(['script', 'iframe', 'frame', 'frameset', 'object', 'embed', 'applet', 'base', 'portal'])

/** Attributes that hold a single URL (matched by local name, so `xlink:href` is covered, too). */
const URL_ATTRIBUTES = new Set(['href', 'src', 'data', 'poster', 'background', 'cite', 'longdesc', 'manifest', 'codebase', 'ping', 'profile', 'icon', 'usemap', 'to', 'from', 'by', 'values'])

/** Attributes that are dropped no matter what they contain. */
const DROPPED_ATTRIBUTES = new Set(['srcdoc', 'action', 'formaction'])

const SAFE_DATA_URL = /^data:(image\/|audio\/|video\/|font\/|application\/(x-)?font|application\/octet-stream)/

/**
 * True if `value` is a URL that must not be kept: a script URL, a data: URL with an active type, or
 * an absolute URL that points to our own origin (the reader's session would apply to it).
 * Relative references and blob: URLs are fine.
 */
export function isUnsafeUrl(value: string, origin: string = location.origin): boolean {
  // Browsers ignore tabs, newlines and leading/trailing control characters and spaces in URLs.
  let n = ''
  for (const ch of value) {
    const c = ch.charCodeAt(0)
    if (c > 0x20 && (c < 0x7f || c > 0x9f)) n += ch
  }
  n = n.toLowerCase()
  if (/^(javascript|vbscript|livescript|mocha):/.test(n)) return true
  if (n.startsWith('data:')) return !SAFE_DATA_URL.test(n)
  if (/^(https?:)?[/\\]{2}/.test(n) || /^https?:/.test(n)) {
    try {
      return new URL(n, origin).origin === origin
    } catch {
      return true
    }
  }
  return false
}

/** Removes script URLs, own-origin URLs and old IE script hooks from CSS. Not a CSS parser on purpose. */
export function sanitizeCss(css: string, origin: string = location.origin): string {
  return css
    .replace(/url\(\s*(["']?)([^)"']*)\1\s*\)/gi, (m, _q: string, url: string) => (isUnsafeUrl(url, origin) ? 'url("")' : m))
    .replace(/@import\s*(["'])([^"'\n]*)\1/gi, (m, _q: string, url: string) => (isUnsafeUrl(url, origin) ? '@import ""' : m))
    .replace(/expression\s*\(/gi, 'blocked(')
    .replace(/-moz-binding\s*:/gi, 'blocked:')
    .replace(/behavior\s*:/gi, 'blocked:')
}

function sanitizeSrcset(value: string, origin: string): string | null {
  for (const part of value.split(',')) {
    const url = part.trim().split(/\s+/)[0] ?? ''
    if (url && isUnsafeUrl(url, origin)) return null
  }
  return value
}

function sanitizeElement(el: Element, origin: string) {
  const name = el.localName.toLowerCase()
  if (REMOVED_ELEMENTS.has(name)) return el.remove()
  if (name === 'meta') {
    const equiv = (el.getAttribute('http-equiv') ?? '').trim().toLowerCase()
    if (equiv === 'refresh' || equiv === 'set-cookie' || equiv === 'content-security-policy') return el.remove()
  }
  // SVG animation that writes to an href (or to an event handler) attribute.
  if (['animate', 'set', 'animatetransform', 'animatemotion'].includes(name)) {
    const target = (el.getAttribute('attributeName') ?? '').trim().toLowerCase()
    if (/^(xlink:|[a-z]+:)?href$/.test(target) || target.startsWith('on') || target.endsWith(':href')) return el.remove()
  }
  const targetsHref = ['animate', 'set'].includes(name)
  for (const attr of Array.from(el.attributes)) {
    const local = attr.localName.toLowerCase()
    const drop = () => el.removeAttributeNode(attr)
    if (local.startsWith('on') || DROPPED_ATTRIBUTES.has(local)) {
      drop()
    } else if (local === 'srcset' || local === 'imagesrcset') {
      if (sanitizeSrcset(attr.value, origin) === null) drop()
    } else if (local === 'style') {
      attr.value = sanitizeCss(attr.value, origin)
    } else if (URL_ATTRIBUTES.has(local)) {
      // `to`, `from`, `by` and `values` only carry URLs for SVG animation of an href.
      const animationValue = ['to', 'from', 'by', 'values'].includes(local)
      if ((!animationValue || targetsHref) && isUnsafeUrl(attr.value, origin)) drop()
    }
  }
  if (name === 'style' && el.textContent) el.textContent = sanitizeCss(el.textContent, origin)
}

function sanitizeProcessingInstructions(doc: Document, origin: string) {
  const walker = doc.createTreeWalker(doc, NodeFilter.SHOW_PROCESSING_INSTRUCTION)
  const bad: Node[] = []
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    const data = (n as ProcessingInstruction).data
    const href = /href\s*=\s*["']([^"']*)["']/i.exec(data)?.[1]
    if (/xsl/i.test(data) || (href !== undefined && isUnsafeUrl(href, origin))) bad.push(n)
  }
  for (const n of bad) n.parentNode?.removeChild(n)
}

function sanitizeDom(doc: Document, origin: string) {
  sanitizeProcessingInstructions(doc, origin)
  for (const el of Array.from(doc.querySelectorAll('*'))) sanitizeElement(el, origin)
}

function normalizeType(type: string): string {
  return type.split(';')[0]!.trim().toLowerCase()
}

/** True for the media types `sanitizeResource` handles. */
export function isSanitizable(type: string): boolean {
  return [XHTML, HTML, SVG, CSS].includes(normalizeType(type))
}

/**
 * Sanitizes the text of a book resource of the given media type. XHTML and SVG stay XML, HTML stays
 * HTML. Invalid XHTML is read as HTML (like foliate-js does); invalid SVG is dropped (empty result).
 * Throws nothing: on an unexpected failure the result is empty.
 */
export function sanitizeDocument(text: string, type: string, origin: string = location.origin): string {
  const t = normalizeType(type)
  try {
    if (t === CSS) return sanitizeCss(text, origin)
    if (t === XHTML || t === SVG) {
      const doc = new DOMParser().parseFromString(text, t)
      const valid = !doc.querySelector('parsererror') && !!doc.documentElement?.namespaceURI
      if (valid) {
        sanitizeDom(doc, origin)
        return new XMLSerializer().serializeToString(doc)
      }
      if (t === SVG) return ''
    }
    if (t === XHTML || t === HTML) {
      const doc = new DOMParser().parseFromString(text, HTML)
      sanitizeDom(doc, origin)
      return '<!DOCTYPE html>\n' + doc.documentElement.outerHTML
    }
  } catch (e) {
    console.warn('sanitizing a book document failed', e)
  }
  return ''
}

/** Like `sanitizeDocument` for whatever foliate-js hands over (string, Blob or bytes); other types pass through. */
export async function sanitizeResource(data: unknown, type: string, origin: string = location.origin): Promise<unknown> {
  if (!isSanitizable(type)) return data
  let text: string
  if (typeof data === 'string') text = data
  else if (data instanceof Blob) text = await data.text()
  else if (data instanceof ArrayBuffer || ArrayBuffer.isView(data)) text = new TextDecoder().decode(data as ArrayBufferView<ArrayBuffer>)
  else return data
  return sanitizeDocument(text, type, origin)
}

/**
 * Hooks the sanitizer into foliate-js' `transformTarget`: its 'data' event carries `detail.data`
 * (possibly a promise) and `detail.type` of each resource and lets the handler replace `data`.
 */
export function installSanitizer(target: EventTarget) {
  target.addEventListener('data', (e) => {
    const detail = (e as CustomEvent<{ data: unknown; type: unknown }>).detail
    const original = detail.data
    // `type` may be a promise, too (it is awaited by foliate-js).
    detail.data = Promise.resolve(detail.type).then((type) => (typeof type === 'string' ? Promise.resolve(original).then((d) => sanitizeResource(d, type)) : original))
  })
}
