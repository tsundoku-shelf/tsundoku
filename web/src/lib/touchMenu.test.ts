import assert from 'node:assert/strict'
import { test } from 'node:test'
import { JSDOM } from 'jsdom'
import { blocksMenu, installTouchMenuGuard } from './touchMenu.ts'

const HTML = `
  <a href="/x"><span id="in-link">label</span></a>
  <button id="button">b</button>
  <img id="img" alt="">
  <div role="tab" id="tab">t</div>
  <p id="text">plain text</p>
  <input id="input"><input type="checkbox" id="check"><textarea id="area"></textarea>
  <div contenteditable="true"><a href="/y" id="editable-link">e</a></div>
  <div class="turn-root">
    <div id="shield"></div>
    <div class="pdf-text" data-select="false"><span id="pdf-idle">a</span></div>
    <div class="pdf-text" data-select="true"><span id="pdf-select">a</span></div>
  </div>`

const page = () => new JSDOM(HTML).window
const { document } = page()
const el = (id: string) => document.getElementById(id)!

test('blocks links, buttons, pictures and roles for touch and pen', () => {
  for (const id of ['in-link', 'button', 'img', 'tab', 'check']) {
    // A checkbox is not in the list; it only must not count as a text field.
    const expected = id !== 'check'
    assert.equal(blocksMenu('touch', el(id)), expected, id)
    assert.equal(blocksMenu('pen', el(id)), expected, id)
  }
  assert.equal(blocksMenu('touch', el('in-link').firstChild), true, 'text node inside a link')
})

test('never blocks the mouse or an unknown pointer (keyboard)', () => {
  for (const type of ['mouse', '']) {
    assert.equal(blocksMenu(type, el('img')), false)
    assert.equal(blocksMenu(type, el('text'), true), false)
  }
})

test('never blocks editable targets', () => {
  for (const id of ['input', 'area', 'editable-link']) {
    assert.equal(blocksMenu('touch', el(id)), false, id)
    assert.equal(blocksMenu('touch', el(id), true), false, id)
  }
})

test('leaves plain text alone unless all is set', () => {
  assert.equal(blocksMenu('touch', el('text')), false)
  assert.equal(blocksMenu('touch', el('text').firstChild), false)
  assert.equal(blocksMenu('touch', el('text').firstChild, true), true)
  assert.equal(blocksMenu('touch', el('check'), true), true)
})

test('blocks the reader page surface, but not the PDF selection mode', () => {
  assert.equal(blocksMenu('touch', el('shield')), true)
  assert.equal(blocksMenu('touch', el('pdf-idle')), true)
  assert.equal(blocksMenu('touch', el('pdf-select')), false)
  assert.equal(blocksMenu('touch', el('pdf-select').firstChild), false)
})

function guarded() {
  const win = page()
  const doc = win.document
  installTouchMenuGuard(doc)
  const img = doc.getElementById('img')!
  const fire = (type: string, pointerType?: string) => {
    const e = new win.MouseEvent(type, { bubbles: true, cancelable: true })
    if (pointerType !== undefined) Object.defineProperty(e, 'pointerType', { value: pointerType })
    img.dispatchEvent(e)
    return e.defaultPrevented
  }
  const key = () => img.dispatchEvent(new win.KeyboardEvent('keydown', { bubbles: true }))
  return { fire, key }
}

test('a plain contextmenu event takes the type of the last pointer', () => {
  const { fire } = guarded()
  assert.equal(fire('contextmenu'), false)
  fire('pointerdown', 'touch')
  assert.equal(fire('contextmenu'), true)
  assert.equal(fire('dragstart'), true)
  fire('pointerdown', 'mouse')
  assert.equal(fire('contextmenu'), false)
  assert.equal(fire('dragstart'), false)
})

test("the event's own pointer type wins", () => {
  const { fire } = guarded()
  fire('pointerdown', 'touch')
  assert.equal(fire('contextmenu', 'mouse'), false)
  fire('pointerdown', 'mouse')
  assert.equal(fire('contextmenu', 'touch'), true)
})

test('the keyboard menu key works after a touch', () => {
  const { fire, key } = guarded()
  fire('pointerdown', 'touch')
  key()
  assert.equal(fire('contextmenu', ''), false)
})
