import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { uploadFile } from '../../src/data/upload.ts'

interface FakeXHRInstance {
  method: string
  url: string
  async: boolean
  withCredentials: boolean
  status: number
  statusText: string
  responseText: string
  body: FormData | null
  aborted: boolean
  upload: { onprogress: ((e: { lengthComputable: boolean; loaded: number; total: number }) => void) | null }
  onload: (() => void) | null
  onerror: (() => void) | null
  open(method: string, url: string, async?: boolean): void
  send(body: FormData | null): void
  abort(): void
}

let instances: FakeXHRInstance[] = []

class FakeXHR implements FakeXHRInstance {
  method = ''
  url = ''
  async = true
  withCredentials = false
  status = 0
  statusText = ''
  responseText = ''
  body: FormData | null = null
  aborted = false
  upload: { onprogress: ((e: { lengthComputable: boolean; loaded: number; total: number }) => void) | null } = {
    onprogress: null,
  }
  onload: (() => void) | null = null
  onerror: (() => void) | null = null

  constructor() {
    instances.push(this)
  }
  open(method: string, url: string, async = true) {
    this.method = method
    this.url = url
    this.async = async
  }
  send(body: FormData | null) {
    this.body = body
  }
  abort() {
    this.aborted = true
  }
}

beforeEach(() => {
  instances = []
  vi.stubGlobal('XMLHttpRequest', FakeXHR)
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const png = (name = 'cover.png', size = 1024) => new File([new Uint8Array(size)], name, { type: 'image/png' })

describe('uploadFile', () => {
  it('sends the file as same-origin multipart FormData under "file", reports progress, and resolves with the FileRef', async () => {
    const progress: number[] = []
    const file = png('lamp.png', 2000)
    const p = uploadFile('/api/files/products/cover', file, {
      onProgress: (f) => progress.push(f),
    })

    expect(instances).toHaveLength(1)
    const xhr = instances[0]!
    expect(xhr.method).toBe('POST')
    expect(xhr.url).toBe(new URL('/api/files/products/cover', location.href).href)
    expect(xhr.body).toBeInstanceOf(FormData)
    expect(xhr.body?.get('file')).toBe(file)

    xhr.upload.onprogress?.({ lengthComputable: false, loaded: 500, total: 0 })
    xhr.upload.onprogress?.({ lengthComputable: true, loaded: 500, total: 2000 })
    xhr.upload.onprogress?.({ lengthComputable: true, loaded: 2000, total: 2000 })
    expect(progress).toEqual([0.25, 1])

    xhr.status = 201
    xhr.responseText = JSON.stringify({
      id: 42,
      name: 'lamp.png',
      type: 'image/png',
      size: 2000,
    })
    xhr.onload?.()

    await expect(p).resolves.toEqual({
      id: 42,
      name: 'lamp.png',
      type: 'image/png',
      size: 2000,
    })
  })

  it('aborts the XMLHttpRequest and rejects when the AbortSignal aborts (or starts aborted)', async () => {
    const ac = new AbortController()
    const p = uploadFile('/api/files/products/cover', png(), { signal: ac.signal })
    expect(instances).toHaveLength(1)
    const xhr = instances[0]!
    expect(xhr.aborted).toBe(false)

    ac.abort()
    expect(xhr.aborted).toBe(true)
    await expect(p).rejects.toThrow()

    // Already-aborted signal does not send a request.
    const ac2 = new AbortController()
    ac2.abort()
    await expect(uploadFile('/api/files/products/cover', png(), { signal: ac2.signal })).rejects.toThrow()
    expect(instances).toHaveLength(1)
  })

  it('rejects non-2xx responses with Warp’s ApiError shape ({ status, code, message, fields })', async () => {
    const p = uploadFile('/api/files/products/cover', png())
    const xhr = instances[0]!
    xhr.status = 422
    xhr.statusText = 'Unprocessable Entity'
    xhr.responseText = JSON.stringify({
      error: {
        code: 'invalid',
        message: 'Check the fields.',
        fields: { file: 'The file is not an allowed type.' },
      },
    })
    xhr.onload?.()

    await expect(p).rejects.toMatchObject({
      status: 422,
      code: 'invalid',
      message: 'Check the fields.',
      fields: { file: 'The file is not an allowed type.' },
    })

    // Non-JSON 502 falls back to code: 'http'.
    const p2 = uploadFile('/api/files/products/cover', png())
    const xhr2 = instances[1]!
    xhr2.status = 502
    xhr2.statusText = 'Bad Gateway'
    xhr2.responseText = 'upstream failed'
    xhr2.onload?.()

    await expect(p2).rejects.toMatchObject({
      status: 502,
      code: 'http',
      message: 'Bad Gateway',
      fields: {},
    })

    // Network error rejects with status: 0, code: 'network'.
    const p3 = uploadFile('/api/files/products/cover', png())
    const xhr3 = instances[2]!
    xhr3.onerror?.()

    await expect(p3).rejects.toMatchObject({
      status: 0,
      code: 'network',
      message: 'The server could not be reached.',
      fields: {},
    })
  })

  it('refuses cross-origin absolute and protocol-relative URLs before opening an XMLHttpRequest, and opens the checked same-origin URL even when <base href> points elsewhere', async () => {
    await expect(uploadFile('https://evil.example.com/api/files/products/cover', png())).rejects.toMatchObject({
      status: 0,
      code: 'origin',
      message: 'uploadFile: the upload URL must be on the same origin as this page.',
      fields: {},
    })
    await expect(uploadFile('//evil.example.com/api/files/products/cover', png())).rejects.toMatchObject({
      status: 0,
      code: 'origin',
      message: 'uploadFile: the upload URL must be on the same origin as this page.',
      fields: {},
    })
    expect(instances).toHaveLength(0)

    const base = document.createElement('base')
    base.href = 'https://evil.example.com/sub/'
    document.head.appendChild(base)
    try {
      void uploadFile('api/files/products/cover', png())
      expect(instances).toHaveLength(1)
      expect(instances[0]!.url).toBe(new URL('api/files/products/cover', location.href).href)
      expect(new URL(instances[0]!.url, base.href).origin).toBe(new URL(location.href).origin)
    } finally {
      base.remove()
    }
  })
})
