// Run with: node --test src/reader/book/sanitize.test.ts   (or `npm test`)
import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'

const ORIGIN = 'https://reader.example.com'
const XHTML = 'application/xhtml+xml'

// The sanitizer uses the browser's DOM APIs; provide jsdom's.
const { window } = new JSDOM('', { url: ORIGIN })
Object.assign(globalThis, {
  DOMParser: window.DOMParser,
  XMLSerializer: window.XMLSerializer,
  NodeFilter: window.NodeFilter,
  location: window.location,
})
const { sanitizeDocument, sanitizeResource, sanitizeCss, isUnsafeUrl, installSanitizer } = await import('./sanitize.ts')

const xhtml = (body: string, head = '') =>
  `<?xml version="1.0" encoding="utf-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="en"><head><title>t</title>${head}</head><body>${body}</body></html>`

const clean = (body: string, head = '') => sanitizeDocument(xhtml(body, head), XHTML, ORIGIN)
const parse = (s: string, type: string) => new window.DOMParser().parseFromString(s, type as DOMParserSupportedType)

test('removes script elements (XHTML, HTML and SVG)', () => {
  const out = clean('<p>hi</p><script>window.pwned = 1</script><script src="x.js"></script>')
  assert.ok(!/<script/i.test(out))
  assert.ok(out.includes('<p>hi</p>'))
  const svg = sanitizeDocument(
    '<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script><circle r="1"/></svg>', 'image/svg+xml', ORIGIN)
  assert.ok(!/script/i.test(svg))
  assert.ok(svg.includes('circle'))
  const html = sanitizeDocument('<html><body><p>a</p><SCRIPT>alert(1)</SCRIPT></body></html>', 'text/html', ORIGIN)
  assert.ok(!/script/i.test(html))
  assert.ok(html.includes('<p>a</p>'))
})

test('removes event handler attributes on all elements', () => {
  const out = clean('<p onclick="x()" ONMOUSEOVER="x()">a</p><img src="a.png" onerror="x()"/><svg xmlns="http://www.w3.org/2000/svg" onload="x()"><rect onfocus="x()"/></svg>')
  assert.ok(!/\bon[a-z]+=/i.test(out), out)
  assert.ok(out.includes('src="a.png"'))
})

test('removes javascript:, vbscript: and data:text/html URLs', () => {
  const out = clean(
    '<a href="javascript:alert(1)">a</a><a href=" Java&#9;script:alert(1)">b</a><a href="vbscript:x">c</a>' +
      '<a href="data:text/html,&lt;script&gt;1&lt;/script&gt;">d</a><img src="data:image/png;base64,AAAA"/>' +
      '<form action="javascript:x()"><button formaction="javascript:x()">s</button></form>' +
      '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="javascript:x()"><text>t</text></a></svg>',
  )
  assert.ok(!/javascript|vbscript|text\/html|formaction|action=/i.test(out), out)
  assert.ok(out.includes('data:image/png;base64,AAAA'))
})

test('removes iframe, object, embed, base, meta refresh and srcdoc', () => {
  const out = clean(
    '<iframe src="a.html" srcdoc="&lt;script&gt;1&lt;/script&gt;"></iframe><object data="a.swf"></object><embed src="a"/><applet code="a"></applet><p>keep</p>',
    '<base href="https://evil.example/"/><meta http-equiv="refresh" content="0;url=https://evil.example"/><meta http-equiv="Content-Type" content="text/html"/>',
  )
  assert.ok(!/iframe|<object|<embed|applet|<base|refresh|srcdoc/i.test(out), out)
  assert.ok(out.includes('keep'))
  assert.ok(out.includes('Content-Type'))
})

test('removes SVG animations targeting href and foreignObject scripts', () => {
  const out = clean(
    '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="#x"><animate attributeName="xlink:href" values="javascript:alert(1)"/><set attributeName="href" to="javascript:alert(1)"/><text>t</text></a>' +
      '<foreignObject><body xmlns="http://www.w3.org/1999/xhtml"><script>alert(1)</script><p>fo</p></body></foreignObject></svg>',
  )
  assert.ok(!/javascript|animate|<set|script/i.test(out), out)
  assert.ok(out.includes('fo</p>'))
})

test('removes absolute URLs to the own origin, keeps external and relative ones', () => {
  const out = clean(
    `<a href="${ORIGIN}/api/books">own</a><img src="${ORIGIN}/api/me"/><img src="//reader.example.com/api/x"/>` +
      '<a href="https://example.org/page">ext</a><a href="chapter2.xhtml#n1">rel</a><img src="../images/a.png"/><img src="blob:https://reader.example.com/1234"/>' +
      `<img srcset="a.png 1x, ${ORIGIN}/api/x 2x" src="a.png"/>`,
  )
  assert.ok(!out.includes('/api/'), out)
  assert.ok(out.includes('href="https://example.org/page"'))
  assert.ok(out.includes('chapter2.xhtml#n1'))
  assert.ok(out.includes('../images/a.png'))
  assert.ok(out.includes('src="blob:https://reader.example.com/1234"'))
  assert.ok(!out.includes('srcset'))
})

test('isUnsafeUrl', () => {
  for (const u of ['javascript:1', ' \tJAVASCRIPT:1', 'https://reader.example.com/x', 'HTTPS://READER.EXAMPLE.COM', '\\\\reader.example.com/x', 'data:text/html;base64,AA'])
    assert.ok(isUnsafeUrl(u, ORIGIN), u)
  for (const u of ['', '#a', 'a.xhtml', '/x', 'https://reader.example.com.evil.example/', 'http://reader.example.com:8080/', 'mailto:a@b.c', 'data:image/png;base64,AA'])
    assert.ok(!isUnsafeUrl(u, ORIGIN), u)
})

test('benign XHTML stays intact: namespaces, epub:type, ruby, footnotes, CSS', () => {
  const body =
    '<section epub:type="chapter"><h1 id="c1">T</h1><p><ruby>漢<rp>(</rp><rt>kan</rt><rp>)</rp></ruby>字<a href="#fn1" epub:type="noteref" id="r1">1</a></p>' +
    '<img src="blob:https://reader.example.com/abc" alt="x" style="width:10px;background:url(blob:https://reader.example.com/def)"/></section>' +
    '<aside epub:type="footnote" id="fn1"><p>note <a href="#r1">back</a></p></aside>'
  const head = '<link rel="stylesheet" href="blob:https://reader.example.com/css"/><style>p { color: red; } @font-face { src: url("blob:https://reader.example.com/f"); }</style>'
  const out = clean(body, head)
  const doc = parse(out, XHTML)
  assert.equal(doc.querySelector('parsererror'), null)
  assert.equal(doc.documentElement.namespaceURI, 'http://www.w3.org/1999/xhtml')
  assert.equal(doc.querySelector('section')?.getAttributeNS('http://www.idpf.org/2007/ops', 'type'), 'chapter')
  assert.equal(doc.querySelector('a[href="#fn1"]')?.getAttributeNS('http://www.idpf.org/2007/ops', 'type'), 'noteref')
  assert.equal(doc.querySelectorAll('ruby > rt').length, 1)
  assert.equal(doc.querySelector('html')?.getAttribute('xml:lang'), 'en')
  assert.equal(doc.querySelector('img')?.getAttribute('src'), 'blob:https://reader.example.com/abc')
  assert.ok(doc.querySelector('img')?.getAttribute('style')?.includes('blob:https://reader.example.com/def'))
  assert.ok(doc.querySelector('style')?.textContent?.includes('p { color: red; }'))
  assert.ok(doc.querySelector('link')?.getAttribute('href')?.startsWith('blob:'))
  // Idempotent.
  assert.equal(sanitizeDocument(out, XHTML, ORIGIN), out)
})

test('benign SVG keeps its structure; invalid SVG is dropped', () => {
  const svg = '<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 1 1"><image xlink:href="blob:https://reader.example.com/i" width="1" height="1"/></svg>'
  const out = sanitizeDocument(svg, 'image/svg+xml', ORIGIN)
  const doc = parse(out, 'image/svg+xml')
  assert.equal(doc.documentElement.getAttribute('viewBox'), '0 0 1 1')
  assert.equal(doc.querySelector('image')?.getAttributeNS('http://www.w3.org/1999/xlink', 'href'), 'blob:https://reader.example.com/i')
  assert.equal(sanitizeDocument('<svg><unclosed', 'image/svg+xml', ORIGIN), '')
})

test('invalid XHTML falls back to HTML parsing and is sanitized too', () => {
  const out = sanitizeDocument('<html><body><p>a<br><script>x()</script><p onclick="x()">b</body></html>', XHTML, ORIGIN)
  assert.ok(!/script|onclick/i.test(out))
  assert.ok(out.includes('b'))
})

test('processing instructions: xsl and javascript stylesheets are removed', () => {
  const out = sanitizeDocument(
    '<?xml version="1.0"?><?xml-stylesheet type="text/xsl" href="x.xsl"?><?xml-stylesheet href="javascript:1"?><?xml-stylesheet type="text/css" href="blob:https://reader.example.com/s"?><html xmlns="http://www.w3.org/1999/xhtml"><body/></html>',
    XHTML,
    ORIGIN,
  )
  assert.ok(!/xsl|javascript/i.test(out), out)
  assert.ok(out.includes('blob:https://reader.example.com/s'))
})

test('CSS: script URLs, own-origin URLs and expression() are neutralised', () => {
  const out = sanitizeCss(
    `a{background:url(javascript:alert(1))} b{background:url("${ORIGIN}/api/x")} c{width:expression(alert(1));-moz-binding:url(x)} @import "${ORIGIN}/x.css"; d{background:url(blob:${ORIGIN}/1)} e{background:url(img/a.png)}`,
    ORIGIN,
  )
  assert.ok(!/javascript|\/api\/|expression|-moz-binding|x\.css/i.test(out), out)
  assert.ok(out.includes('url(blob:'))
  assert.ok(out.includes('url(img/a.png)'))
})

test('sanitizeResource handles strings, Blobs and bytes and passes other types through', async () => {
  const src = xhtml('<script>1</script><p>x</p>')
  for (const data of [src, new Blob([src]), new TextEncoder().encode(src)]) {
    const out = (await sanitizeResource(data, 'application/xhtml+xml; charset=utf-8', ORIGIN)) as string
    assert.ok(!out.includes('script') && out.includes('<p>x</p>'))
  }
  const png = new Blob(['<script>'], { type: 'image/png' })
  assert.equal(await sanitizeResource(png, 'image/png', ORIGIN), png)
})

test("installSanitizer rewrites the data event of foliate-js' transformTarget", async () => {
  const target = new EventTarget()
  installSanitizer(target)
  const detail: { data: unknown; type: string } = { data: Promise.resolve(xhtml('<p onclick="x()">a</p>')), type: XHTML }
  target.dispatchEvent(new CustomEvent('data', { detail }))
  const out = (await detail.data) as string
  assert.ok(!out.includes('onclick') && out.includes('>a</p>'))
})

// The point of the sanitizer: a book script must not run even if the CSP is missing.
test('book scripts do not run once the document is sanitized (no CSP, scripts enabled)', async () => {
  const evil = xhtml(
    '<p id="p" onclick="window.marker_click = 1">x</p><img src="x" onerror="window.marker_error = 1"/>' +
      '<svg xmlns="http://www.w3.org/2000/svg" onload="window.marker_svg = 1"><script>window.marker_svgscript = 1</script></svg>' +
      '<script>window.marker_script = 1</script><iframe srcdoc="&lt;script&gt;window.parent.marker_frame = 1&lt;/script&gt;"></iframe>',
    '<script src="data:text/javascript,window.marker_ext=1"></script>',
  ).replace('<body>', '<body onload="window.marker_load = 1">')
  const markers = ['marker_script', 'marker_load', 'marker_svgscript', 'marker_svg', 'marker_click', 'marker_frame']

  const run = async (html: string) => {
    const dom = new JSDOM(html, { url: ORIGIN + '/book.xhtml', contentType: XHTML, runScripts: 'dangerously' })
    await new Promise((r) => dom.window.addEventListener('load', r, { once: true }))
    dom.window.document.getElementById('p')?.click()
    const w = dom.window as unknown as Record<string, unknown>
    const set = markers.filter((m) => w[m] !== undefined)
    dom.window.close()
    return set
  }

  // Control: the harness really runs book scripts when the document is not sanitized.
  const unsanitized = await run(evil)
  assert.ok(unsanitized.includes('marker_script') && unsanitized.includes('marker_load') && unsanitized.includes('marker_click'), String(unsanitized))

  assert.deepEqual(await run(sanitizeDocument(evil, XHTML, ORIGIN)), [])
})
