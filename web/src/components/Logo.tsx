/** The wordmark with the Japanese name for a pile of unread books. */
export function Logo() {
  return (
    <span className="logo">
      <span className="logo-word">Tsundoku</span>
      <span className="logo-kanji" lang="ja" aria-hidden="true">
        積ん読
      </span>
    </span>
  )
}
