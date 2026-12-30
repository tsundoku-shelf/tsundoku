// Speed and voice of reading aloud, kept on this device: the voices differ from device to device.

export type SpeechPrefs = { rate: number; voices: Record<string, string> }

const KEY = 'tsundoku.reader.speech'
export const RATES = Array.from({ length: 14 }, (_, i) => (i + 7) / 10)

export function loadPrefs(): SpeechPrefs {
  try {
    const v = JSON.parse(localStorage.getItem(KEY) ?? '{}') as Partial<SpeechPrefs> | null
    return { rate: RATES.includes(v?.rate ?? 0) ? v!.rate! : 1, voices: typeof v?.voices === 'object' && v.voices ? v.voices : {} }
  } catch {
    return { rate: 1, voices: {} }
  }
}

export function savePrefs(p: SpeechPrefs) {
  try {
    localStorage.setItem(KEY, JSON.stringify(p))
  } catch {
    // storage unavailable
  }
}
