// Fuego errors are RFC 9457 problem+json; show the detail instead of the blob.
export async function responseError(res: Response, fallback: string): Promise<Error> {
  const text = await res.text().catch(() => '')
  if (!text) return new Error(fallback)
  try {
    const problem = JSON.parse(text)
    const detail = problem?.detail || problem?.title
    if (typeof detail === 'string' && detail) return new Error(detail)
  } catch {
    // not JSON: fall through to the raw text
  }
  return new Error(text)
}

export function convertFile(provider: string, file: File, password?: string): Promise<Response> {
  const formData = new FormData()
  formData.append('file', file)
  if (password) {
    formData.append('password', password)
  }

  return fetch(`/convert/${provider}`, {
    method: 'POST',
    body: formData,
  })
}

// --- Provider config lifecycle ---

export async function downloadConfig(): Promise<Blob> {
  const res = await fetch('/config', { method: 'GET' })
  if (!res.ok) {
    throw await responseError(res, 'Sample config unavailable')
  }
  return res.blob()
}

export async function uploadConfig(file: File): Promise<void> {
  const res = await fetch('/config', {
    method: 'POST',
    body: file,
    headers: { 'Content-Type': 'application/json' },
  })
  if (!res.ok) {
    throw await responseError(res, 'Invalid config')
  }
}

export async function unloadConfig(): Promise<boolean> {
  const res = await fetch('/config', { method: 'DELETE' })
  if (!res.ok) {
    throw await responseError(res, 'Unload failed')
  }
  return true
}
