interface Conversion {
  id: string
  provider: string
  filename: string
  timestamp: string
  success: boolean
}

const STORAGE_KEY = 'actual-helper-conversions'
const MAX_ENTRIES = 50

export function loadHistory(): Conversion[] {
  try {
    const raw = localStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    if (!Array.isArray(parsed)) return []
    return parsed
      .filter(
        (entry: Conversion) =>
          entry &&
          typeof entry.id === 'string' &&
          typeof entry.provider === 'string' &&
          typeof entry.filename === 'string' &&
          typeof entry.timestamp === 'string',
      )
      .slice(0, MAX_ENTRIES)
  } catch {
    return []
  }
}

export function saveHistory(conversions: Conversion[]): void {
  localStorage.setItem(STORAGE_KEY, JSON.stringify(conversions))
}

export function addConversion(conversion: Conversion): Conversion[] {
  const history = loadHistory()
  history.unshift(conversion)
  if (history.length > MAX_ENTRIES) history.length = MAX_ENTRIES
  saveHistory(history)
  return history
}

export function clearHistory(): void {
  localStorage.removeItem(STORAGE_KEY)
}

export type { Conversion }
