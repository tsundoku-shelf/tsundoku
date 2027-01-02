// How long a book has been read in this reader session: opening it only briefly does not mark it as
// started. Times are in ms from any clock that only moves forward, and are passed in.

/** A book that is not being read yet is saved only after it was open this long. */
export const STARTS_AFTER_MS = 60 * 1000

/**
 * Counts the time the page is visible. A position reported while it is hidden means the book is read
 * aloud with the screen off (or in the background), so the time up to that report counts too.
 * `started`: the book is already being read, there is nothing to wait for.
 */
export function createReadingClock(started: boolean, visible: boolean, now: number) {
  let total = started ? STARTS_AFTER_MS : 0
  let since = now
  const count = (at: number) => {
    total += at - since
    since = at
  }
  return {
    show(at: number) {
      if (!visible) since = at
      visible = true
    },
    hide(at: number) {
      if (visible) count(at)
      visible = false
    },
    report(at: number) {
      if (!visible) count(at)
    },
    /** Time still missing; 0 once the book counts as started, and it stays 0. */
    remaining(at: number) {
      return Math.max(0, STARTS_AFTER_MS - total - (visible ? at - since : 0))
    },
  }
}
