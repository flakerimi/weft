// Uploads a file to a Warp file upload route (`POST /api/files/<table>/<field>`)
// as same-origin multipart FormData via XMLHttpRequest, reporting upload
// progress and rejecting non-2xx responses with the ApiError shape that
// EntityDialog and DataTable read.

export type FileRef = {
  id: number
  name: string
  type: string
  size: number
  url?: string
}

interface UploadErrorShape {
  status: number
  code: string
  message: string
  fields: Record<string, string>
}

function makeUploadError(status: number, code: string, message: string, fields: Record<string, string> = {}): Error & UploadErrorShape {
  const err = new Error(message) as Error & UploadErrorShape
  err.name = 'ApiError'
  err.status = status
  err.code = code
  err.fields = fields
  return err
}

function parseFailure(status: number, statusText: string, text: string): Error & UploadErrorShape {
  try {
    const shape: unknown = JSON.parse(text)
    const error = typeof shape === 'object' && shape !== null ? (shape as { error?: unknown }).error : undefined
    if (typeof error === 'object' && error !== null) {
      const { code, message, fields } = error as { code?: unknown; message?: unknown; fields?: unknown }
      if (typeof code === 'string' && typeof message === 'string') {
        const fieldMap = typeof fields === 'object' && fields !== null ? (fields as Record<string, string>) : {}
        return makeUploadError(status, code, message, fieldMap)
      }
    }
  } catch {
    // Fall through to generic HTTP failure.
  }
  return makeUploadError(status, 'http', statusText || String(status))
}

export function uploadFile(
  url: string,
  file: File,
  opts?: { signal?: AbortSignal; onProgress?: (fraction: number) => void },
): Promise<FileRef> {
  return new Promise<FileRef>((resolve, reject) => {
    const signal = opts?.signal
    if (signal?.aborted) {
      reject(signal.reason instanceof Error ? signal.reason : new DOMException('The upload was aborted.', 'AbortError'))
      return
    }
    const base = typeof location !== 'undefined' && location.href ? location.href : 'http://localhost/'
    let target: URL
    let origin: string
    try {
      origin = new URL(base).origin
      target = new URL(url, base)
    } catch {
      reject(makeUploadError(0, 'origin', 'uploadFile: the upload URL must be on the same origin as this page.'))
      return
    }
    if (target.origin !== origin) {
      reject(makeUploadError(0, 'origin', 'uploadFile: the upload URL must be on the same origin as this page.'))
      return
    }
    const xhr = new XMLHttpRequest()
    xhr.open('POST', target.href, true)
    xhr.withCredentials = true

    const onAbort = () => {
      xhr.abort()
      reject(signal?.reason instanceof Error ? signal.reason : new DOMException('The upload was aborted.', 'AbortError'))
    }
    signal?.addEventListener('abort', onAbort, { once: true })
    const cleanup = () => signal?.removeEventListener('abort', onAbort)

    if (xhr.upload && opts?.onProgress) {
      const report = opts.onProgress
      xhr.upload.onprogress = (e: { lengthComputable: boolean; loaded: number; total: number }) => {
        if (e.lengthComputable && e.total > 0) {
          report(Math.min(1, Math.max(0, e.loaded / e.total)))
        }
      }
    }

    xhr.onload = () => {
      cleanup()
      if (xhr.status >= 200 && xhr.status < 300) {
        try {
          const parsed = JSON.parse(xhr.responseText) as FileRef
          resolve(parsed)
        } catch {
          reject(makeUploadError(xhr.status, 'http', 'The answer was not JSON.'))
        }
        return
      }
      reject(parseFailure(xhr.status, xhr.statusText, xhr.responseText))
    }

    xhr.onerror = () => {
      cleanup()
      reject(makeUploadError(0, 'network', 'The server could not be reached.'))
    }

    const form = new FormData()
    form.append('file', file)
    xhr.send(form)
  })
}
