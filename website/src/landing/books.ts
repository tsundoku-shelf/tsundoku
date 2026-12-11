// Spines on the hero shelf. Sizes are in em of the shelf (which scales with its width).
// c/f: cloth and lettering in Paper; ci/fi: flat fill and lettering in Ink.
export interface Book {
  title: string
  h: number
  w: number
  c: string
  f: string
  ci: string
  fi: string
  serif?: boolean
  lean?: boolean
}

const INK = [
  ['#111111', '#f4f1ea'],
  ['#ffffff', '#111111'],
  ['#ff6a2b', '#111111'],
  ['#d9d4c7', '#111111'],
]

const raw: Omit<Book, 'ci' | 'fi'>[] = [
  { title: 'Moby-Dick', h: 12.5, w: 2.6, c: '#2d4a8a', f: '#eef2fb', serif: true },
  { title: 'Middlemarch', h: 10.5, w: 2.3, c: '#7a2e2a', f: '#f4ece4', serif: true },
  { title: 'Dracula', h: 11.5, w: 2.0, c: '#2b2a27', f: '#f4f1ea' },
  { title: 'Frankenstein', h: 9.5, w: 2.4, c: '#3d6b4f', f: '#eef6f0', serif: true },
  { title: 'Emma', h: 8.8, w: 1.7, c: '#b98d33', f: '#1f1a10', serif: true },
  { title: 'Little Nemo', h: 13.4, w: 2.9, c: '#4a3f7a', f: '#f2efff' },
  { title: 'The Time Machine', h: 10.2, w: 2.2, c: '#1f5866', f: '#e6f4f6' },
  { title: "Alice's Adventures in Wonderland", h: 12.0, w: 2.5, c: '#8e6a2e', f: '#fbf3e4', serif: true },
  { title: 'Treasure Island', h: 9.2, w: 2.1, c: '#7a2e2a', f: '#f4ece4' },
  { title: "Grimms' Fairy Tales", h: 11.0, w: 2.4, c: '#3d6b4f', f: '#eef6f0', serif: true },
  { title: 'Faust', h: 8.6, w: 1.8, c: '#2d4a8a', f: '#eef2fb', serif: true },
  { title: 'Effi Briest', h: 10.0, w: 2.0, c: '#b98d33', f: '#1f1a10', serif: true, lean: true },
]

export const books: Book[] = raw.map((b, i) => ({ ...b, ci: INK[i % 4][0], fi: INK[i % 4][1] }))
