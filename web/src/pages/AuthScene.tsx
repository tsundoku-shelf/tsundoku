import { memo, type CSSProperties } from 'react'

// The animated shelf on the login and setup pages: plain spans, CSS animations, no per-frame JS.
// Books are placed left to right, a pile is stacked bottom-up, and a leaning book is placed
// upright and then tips until it rests on its neighbour. Colours come from the theme's spine tokens.

type Spine = { w: number; h: number; c: number }
type Item =
  | { kind: 'book'; i: number; delay: number; lean?: number; spine: Spine }
  | { kind: 'slot'; i: number; spine: Spine }
  | { kind: 'spacer'; w: number }
  | { kind: 'gap' }
  | { kind: 'pile'; books: { spine: Spine; off: number; delay: number }[] }

/** [width, height, colour (0 to 7)] */
const sp = (w: number, h: number, c: number, k: number): Spine => ({ w: Math.round(w * k), h: Math.round(h * k), c })

function build(desk: boolean): { rows: Item[][]; takeIdx: number } {
  const k = desk ? 1 : 0.74
  let n = 0
  const book = (w: number, h: number, c: number, lean?: number): Item => {
    const i = n++
    return { kind: 'book', i, delay: 150 + i * 120, lean, spine: sp(w, h, c, k) }
  }
  const slot = (w: number, h: number, c: number): Item => ({ kind: 'slot', i: n++, spine: sp(w, h, c, k) })
  // A leaning book rests its top corner on the neighbour, so the gap is height * sin(angle).
  const spacer = (h: number, deg: number): Item => ({ kind: 'spacer', w: Math.round(h * k * Math.sin((Math.abs(deg) * Math.PI) / 180)) })
  const gap: Item = { kind: 'gap' }
  const pile = (list: [number, number, number, number][], start: number): Item => ({
    kind: 'pile',
    books: list.map(([w, h, c, off], j) => ({
      spine: sp(w, h, c, k),
      off: Math.round(off * k),
      delay: start + (list.length - 1 - j) * 160,
    })),
  })
  if (desk) {
    const r1 = [
      book(26, 150, 0), book(22, 132, 1), book(30, 158, 2), book(24, 140, 3), book(20, 120, 4),
      book(28, 152, 5), book(24, 138, 6), book(32, 160, 7), book(22, 128, 1), book(26, 146, 0),
      spacer(142, 12), book(24, 142, 2, -12), gap,
    ]
    const r2 = [
      book(24, 136, 4, 10), spacer(136, 10), book(28, 148, 6), book(22, 126, 0), book(26, 140, 1), book(30, 154, 3),
      slot(26, 144, 5), gap,
      pile([[132, 20, 2, 6], [150, 24, 7, -4], [124, 18, 3, 10], [144, 22, 1, 0], [138, 20, 0, -8]], 2300),
    ]
    return { rows: [r1, r2], takeIdx: 7 }
  }
  const p1 = [
    book(26, 150, 0), book(22, 132, 1), book(30, 158, 2), book(24, 140, 3), book(28, 152, 5), book(24, 138, 6),
    slot(26, 144, 4), spacer(128, 12), book(22, 128, 7, -12), gap,
    pile([[132, 20, 2, 6], [150, 24, 7, -4], [124, 18, 3, 10], [144, 22, 1, 0]], 1300),
  ]
  return { rows: [p1], takeIdx: 3 }
}

const variants = { desk: build(true), phone: build(false) }

function SpineEl({ s, lean, delay }: { s: Spine; lean?: number; delay?: number }) {
  const style: CSSProperties & Record<string, string | number> = {
    width: s.w,
    height: s.h,
    background: `var(--spine-${s.c + 1}-bg)`,
    color: `var(--spine-${s.c + 1}-fg)`,
  }
  if (lean) {
    style['--lean'] = `${lean}deg`
    style.transform = `rotate(${lean}deg)`
    style.transformOrigin = lean < 0 ? 'bottom left' : 'bottom right'
    style.animationDelay = `${(delay ?? 0) + 650}ms`
  }
  return <span className={lean ? 'au-sp au-lean' : 'au-sp'} style={style} />
}

function Book({ s, delay, lean, isNew, take }: { s: Spine; delay: number; lean?: number; isNew?: boolean; take?: string }) {
  const cls = ['au-in', isNew && 'au-new', lean && 'au-in-lean', take].filter(Boolean).join(' ')
  return (
    <span className={cls} style={{ animationDelay: `${delay}ms` }}>
      <span className="au-hopper">
        <SpineEl s={s} lean={lean} delay={delay} />
      </span>
    </span>
  )
}

/** One row of books, piles and spacers. */
function Row({ items, added, takeIdx, takeCls }: { items: Item[]; added: boolean; takeIdx?: number; takeCls?: string }) {
  return (
    <div className="au-row">
      {items.map((it, x) => {
        switch (it.kind) {
          case 'book':
            return <Book key={x} s={it.spine} delay={it.delay} lean={it.lean} take={it.i === takeIdx ? takeCls : undefined} />
          case 'slot':
            // The slot is reserved from the start, so adding the book remounts nothing. It stays
            // empty (zero width) until then, so a leaning neighbour still rests on its book.
            return (
              <span key={x} className="au-slot" style={{ width: added ? it.spine.w : 0 }}>
                {added && <Book s={it.spine} delay={0} isNew />}
              </span>
            )
          case 'spacer':
            return <span key={x} className="au-spacer" style={{ width: it.w }} />
          case 'gap':
            return <span key={x} className="au-gap" />
          case 'pile':
            return (
              <span key={x} className="au-pile">
                {it.books.map((b, j) => (
                  <span key={j} className="au-in" style={{ animationDelay: `${b.delay}ms`, marginLeft: b.off }}>
                    <SpineEl s={b.spine} />
                  </span>
                ))}
              </span>
            )
        }
      })}
    </div>
  )
}

function Shelf({ variant, added, take }: { variant: 'desk' | 'phone'; added: boolean; take: number }) {
  // Alternating between two identical animations restarts it without any state or timer.
  const takeCls = take ? (take % 2 ? 'au-take au-take-a' : 'au-take au-take-b') : ''
  const { rows, takeIdx } = variants[variant]
  return (
    <div className={`au-shelf au-shelf-${variant}`}>
      {rows.map((row, r) => (
        <div key={r}>
          <Row items={row} added={added} takeIdx={takeIdx} takeCls={takeCls} />
          <div className="au-board" />
        </div>
      ))}
    </div>
  )
}

/** A single short row for the account page: eight books and one leaning, scaled by `k`. */
function buildMini(k: number): Item[] {
  let n = 0
  const book = (w: number, h: number, c: number, lean?: number): Item => {
    const i = n++
    return { kind: 'book', i, delay: 200 + i * 110, lean, spine: sp(w, h, c, k) }
  }
  return [
    { kind: 'gap' }, book(26, 150, 0), book(22, 132, 1), book(30, 158, 2), book(24, 140, 3), book(28, 152, 4),
    book(24, 138, 5), book(32, 160, 6), book(22, 128, 7),
    { kind: 'spacer', w: Math.round(140 * k * Math.sin((12 * Math.PI) / 180)) },
    book(24, 140, 1, -12), { kind: 'gap' },
  ]
}
const mini = { desk: buildMini(0.72), phone: buildMini(0.48) }

/** The small shelf in the hero of the account page. CSS shows the matching size. */
export const MiniShelf = memo(function MiniShelf() {
  return (
    <>
      {(['desk', 'phone'] as const).map((v) => (
        <div key={v} className={`au-mini au-mini-${v}`}>
          <Row items={mini[v]} added={false} />
          <div className="au-board" />
        </div>
      ))}
    </>
  )
})

/** Both shelf layouts are rendered; CSS shows the two-row one on wide screens and the one-row one on phones. */
export const AuthShelf = memo(function AuthShelf({ added, take }: { added: boolean; take: number }) {
  return (
    <>
      <Shelf variant="desk" added={added} take={take} />
      <Shelf variant="phone" added={added} take={take} />
    </>
  )
})
