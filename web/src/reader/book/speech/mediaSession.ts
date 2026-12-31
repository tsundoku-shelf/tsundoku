// The controls of the system (lock screen, headset) for reading aloud. Browsers show them for audio
// elements, so for the voices of the server.

type Controls = {
  readonly open: boolean
  readonly state: string
  readonly title: string
  readonly author: string
  toggle(): void
  skip(dir: 1 | -1): void
}

export function connectMediaSession(speech: Controls) {
  const media = typeof navigator === 'undefined' ? undefined : navigator.mediaSession
  let shown = ''
  const actions = (on: boolean) => {
    const set = (action: MediaSessionAction, fn: () => void) => {
      try {
        media?.setActionHandler(action, on ? fn : null)
      } catch {
        // not an action of this browser
      }
    }
    set('play', () => speech.state !== 'playing' && speech.toggle())
    set('pause', () => speech.state === 'playing' && speech.toggle())
    set('previoustrack', () => speech.skip(-1))
    set('nexttrack', () => speech.skip(1))
  }
  const clear = () => {
    if (!media || !shown) return
    shown = ''
    media.metadata = null
    media.playbackState = 'none'
    actions(false)
  }
  return {
    update() {
      if (!media || typeof MediaMetadata !== 'function') return
      if (!speech.open) return clear()
      const state = speech.state === 'playing' ? 'playing' : 'paused'
      if (shown !== speech.title) {
        if (!shown) actions(true)
        shown = speech.title
        media.metadata = new MediaMetadata({ title: speech.title, artist: speech.author })
      }
      media.playbackState = state
    },
    close: clear,
  }
}
