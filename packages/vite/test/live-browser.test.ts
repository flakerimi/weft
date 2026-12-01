// The live island and DataTable in a real browser against a real Warp app
// (dbtest/liveapp/main.go, with data.Module(), events.Module(), live.Module()
// and a products resource):
// - the built page loads, hydrates without console errors or warnings, opens
//   GET /api/live?topic=products&topic=sales, and shows "Live 0" and the
//   products table;
// - POST /api/products adds a row and the live DataTable shows it without a
//   page reload;
// - restarting the Warp app on the same port and database causes the browser's
//   EventSource to reconnect with its old boot-id, receive `reset` from the
//   new boot, and re-read the table so a product added across the restart
//   appears automatically.
import { spawn, spawnSync, type ChildProcess } from 'node:child_process'
import { cpSync, existsSync, mkdirSync, mkdtempSync, rmSync, symlinkSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import type { Readable, Writable } from 'node:stream'
import { fileURLToPath } from 'node:url'
import { afterEach, describe, expect, it } from 'vitest'
import { buildSite } from '../src/build.ts'

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url))

function chromePath(): string {
  if (process.env.CHROME_PATH) return process.env.CHROME_PATH
  for (const p of ['/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', '/Applications/Chromium.app/Contents/MacOS/Chromium']) {
    if (existsSync(p)) return p
  }
  for (const name of ['google-chrome', 'google-chrome-stable', 'chromium', 'chromium-browser']) {
    const found = spawnSync('which', [name], { encoding: 'utf8' })
    if (found.status === 0 && found.stdout.trim()) return found.stdout.trim()
  }
  return ''
}

const chrome = chromePath()

interface Message {
  id?: number
  method?: string
  sessionId?: string
  params?: Record<string, unknown>
  result?: Record<string, unknown>
  error?: { message: string }
}

class Browser {
  private next = 0
  private buffer = ''
  private waiting = new Map<number, { done: (r: Record<string, unknown>) => void; fail: (e: Error) => void }>()
  readonly events: Message[] = []
  session = ''

  constructor(private child: ChildProcess) {
    const out = child.stdio[4] as Readable
    out.setEncoding('utf8')
    out.on('data', (chunk: string) => {
      this.buffer += chunk
      for (let end = this.buffer.indexOf('\0'); end !== -1; end = this.buffer.indexOf('\0')) {
        const m = JSON.parse(this.buffer.slice(0, end)) as Message
        this.buffer = this.buffer.slice(end + 1)
        const call = m.id === undefined ? undefined : this.waiting.get(m.id)
        if (call) {
          this.waiting.delete(m.id!)
          if (m.error) call.fail(new Error(m.error.message))
          else call.done(m.result ?? {})
        } else if (m.method) this.events.push(m)
      }
    })
  }

  static async start(userDir: string): Promise<Browser> {
    const args = ['--headless=new', '--remote-debugging-pipe', '--no-first-run', '--no-default-browser-check', '--hide-scrollbars', '--disable-gpu', '--disable-extensions', `--user-data-dir=${userDir}`]
    if (process.getuid?.() === 0) args.push('--no-sandbox')
    const child = spawn(chrome, args, { stdio: ['ignore', 'ignore', 'ignore', 'pipe', 'pipe'] })
    const b = new Browser(child)
    const { targetId } = (await b.call('', 'Target.createTarget', { url: 'about:blank' })) as { targetId: string }
    const { sessionId } = (await b.call('', 'Target.attachToTarget', { targetId, flatten: true })) as { sessionId: string }
    b.session = sessionId
    for (const domain of ['Page', 'Runtime', 'Log', 'Network']) await b.call(b.session, `${domain}.enable`)
    return b
  }

  call(session: string, method: string, params?: Record<string, unknown>): Promise<Record<string, unknown>> {
    const id = ++this.next
    ;(this.child.stdio[3] as Writable).write(JSON.stringify({ id, method, params, ...(session ? { sessionId: session } : {}) }) + '\0')
    return new Promise((done, fail) => this.waiting.set(id, { done, fail }))
  }

  async eval<T>(expression: string): Promise<T> {
    const r = (await this.call(this.session, 'Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true })) as {
      result: { value: T }
      exceptionDetails?: { text: string; exception?: { description?: string } }
    }
    if (r.exceptionDetails) throw new Error(`${expression} threw: ${r.exceptionDetails.exception?.description ?? r.exceptionDetails.text}`)
    return r.result.value
  }

  async wait(method: string, ms = 20_000) {
    const end = Date.now() + ms
    while (!this.events.some((e) => e.method === method && e.sessionId === this.session)) {
      if (Date.now() > end) throw new Error(`no ${method} within ${ms} ms`)
      await new Promise((r) => setTimeout(r, 20))
    }
  }

  async until(expression: string, ms = 15_000) {
    const ok = await this.eval<boolean>(`new Promise((done) => {
      const end = Date.now() + ${ms}
      const check = () => (${expression}) ? done(true) : Date.now() > end ? done(false) : setTimeout(check, 20)
      check()
    })`)
    if (!ok) throw new Error(`never became true: ${expression}`)
  }

  async close() {
    const exited = new Promise((done) => this.child.once('exit', done))
    ;(this.child.stdio[3] as Writable).end()
    const timer = setTimeout(() => this.child.kill('SIGKILL'), 5000)
    if (this.child.exitCode === null && this.child.signalCode === null) await exited
    clearTimeout(timer)
  }

  said(levels: string[]): string[] {
    const out: string[] = []
    for (const e of this.events) {
      const p = e.params as Record<string, any>
      if (e.method === 'Runtime.consoleAPICalled' && levels.includes(p.type)) {
        out.push(`console.${p.type}: ${p.args.map((a: any) => a.value ?? a.description ?? '').join(' ')}`)
      } else if (e.method === 'Runtime.exceptionThrown') {
        out.push(`thrown: ${p.exceptionDetails.exception?.description ?? p.exceptionDetails.text}`)
      } else if (e.method === 'Log.entryAdded' && levels.includes(p.entry.level === 'warning' ? 'warning' : p.entry.level)) {
        out.push(`log.${p.entry.level}: ${p.entry.text} ${p.entry.url ?? ''}`)
      }
    }
    return out
  }
}

async function startLiveApp(bin: string, args: string[]): Promise<{ url: string; addr: string; stop: () => Promise<void> }> {
  const child = spawn(bin, args, { stdio: ['ignore', 'pipe', 'pipe'] })
  let errOut = ''
  child.stderr.setEncoding('utf8')
  child.stderr.on('data', (chunk: string) => (errOut += chunk))
  const url = await new Promise<string>((resolve, reject) => {
    let out = ''
    child.stdout.setEncoding('utf8')
    child.stdout.on('data', (chunk: string) => {
      out += chunk
      const m = /listening on (http:\/\/[^\s]+)/.exec(out)
      if (m) resolve(m[1]!)
    })
    child.once('exit', (code) => reject(new Error(`liveapp exited (${code}): ${errOut}`)))
  })
  const addr = new URL(url).host
  const stop = async () => {
    if (child.exitCode !== null || child.signalCode !== null) return
    const exited = new Promise((done) => child.once('exit', done))
    child.kill('SIGTERM')
    const timer = setTimeout(() => child.kill('SIGKILL'), 5000)
    await exited
    clearTimeout(timer)
  }
  const deadline = Date.now() + 5000
  let ready = false
  while (Date.now() < deadline) {
    if (child.exitCode !== null || child.signalCode !== null) {
      throw new Error(`liveapp exited early (${child.exitCode}): ${errOut}`)
    }
    try {
      const res = await fetch(`${url}/api/products`)
      if (res.status === 200) {
        ready = true
        break
      }
    } catch {
      // Wait for app.Run to finish migrating and start serving HTTP.
    }
    await new Promise((r) => setTimeout(r, 20))
  }
  if (!ready) throw new Error(`liveapp not ready on ${url}: ${errOut}`)
  return { url, addr, stop }
}

const temps: string[] = []
const closers: (() => Promise<unknown>)[] = []
afterEach(async () => {
  for (const close of closers.splice(0).reverse()) await close()
  for (const dir of temps.splice(0)) rmSync(dir, { recursive: true, force: true, maxRetries: 10 })
})

describe('useLive and a live DataTable in a browser against warp/live', { timeout: 90_000 }, () => {
  it.runIf(!chrome && process.env.CI)('needs Chrome in CI', () => {
    throw new Error('no Chrome found, and CI is set: install Chrome or set CHROME_PATH, so the browser tests run')
  })

  it.skipIf(!chrome)('streams product creations to the table and re-reads via reset after the server restarts', async () => {
    const temp = mkdtempSync(join(tmpdir(), 'weft-live-browser-'))
    temps.push(temp)
    const web = join(temp, 'web')
    const dist = join(temp, 'dist')
    const db = join(temp, 'live.db')
    const bin = join(temp, process.platform === 'win32' ? 'liveapp.exe' : 'liveapp')

    cpSync(here('./fixtures/live-island'), web, { recursive: true, filter: (src) => !src.includes('.weft-types') })
    writeFileSync(
      join(web, 'components/Live.vue'),
      `<script setup vapor lang="ts">
import { ref } from 'vue'
import { DataTable, useLive, useLiveSeries, type TableColumn, type TableFetch } from '@weft/ui'

interface Product {
  id: number
  name: string
}
const columns: TableColumn<Product>[] = [{ key: 'name', label: 'Name', rowHeader: true }]
const list: TableFetch<Product> = async () => {
  const res = await fetch('/api/products')
  return (await res.json()) as { items: Product[]; total: number }
}
const topics = ref<string[]>(['products'])
const resets = ref(0)
if (typeof window !== 'undefined') {
  const win = window as unknown as {
    __addExtraTopic?: () => void
    __addMoreTopic?: () => void
    __getResets?: () => number
  }
  win.__addExtraTopic = () => {
    topics.value = ['products', 'extra']
  }
  win.__addMoreTopic = () => {
    topics.value = ['products', 'extra', 'more']
  }
  win.__getResets = () => resets.value
}
const { connected } = useLive('products', () => {}, {
  onReset: () => {
    resets.value++
  },
})
const { points } = useLiveSeries('sales.recorded', (e) => (e.data as { value: number }).value)
</script>

<template>
  <div class="live">
    <p class="state">{{ connected ? 'Live' : 'Waiting' }} {{ points.length }}</p>
    <DataTable :columns="columns" :fetch="list" name="product" caption="Products" :searchable="false" :per-page="5" :live="topics" />
  </div>
</template>
`,
    )
    mkdirSync(join(web, 'public'), { recursive: true })
    symlinkSync(here('../node_modules'), join(web, 'node_modules'))
    await buildSite({ root: web, outDir: dist })

    const dbtestDir = here('../../../dbtest')
    const built = spawnSync('go', ['build', '-o', bin, './liveapp'], { cwd: dbtestDir, encoding: 'utf8' })
    if (built.status !== 0) throw new Error(`go build ./liveapp failed: ${built.stderr}`)

    let app = await startLiveApp(bin, ['-addr', '127.0.0.1:0', '-db', db, '-dist', dist])
    closers.push(() => app.stop())

    const createProduct = async (name: string) => {
      const res = await fetch(`${app.url}/api/products`, {
        method: 'POST',
        headers: { 'content-type': 'application/json', origin: app.url },
        body: JSON.stringify({ name }),
      })
      expect(res.status).toBe(201)
    }

    await createProduct('Kettle')

    const browser = await Browser.start(join(temp, 'chrome'))
    closers.push(() => browser.close())

    // Codex's no-cursor replacement regression: pause the very first GET /api/live before any
    // response or cursor arrives, mount the 'extra' topic so the replacement stream supersedes
    // that initial request while `lastId` is still empty, then release the replacement stream
    // and assert `onReset` is called exactly once (not twice) when the replacement connects.
    await browser.call(browser.session, 'Fetch.enable', {
      patterns: [{ urlPattern: '*/api/live*', requestStage: 'Request' }],
    })
    await browser.call(browser.session, 'Page.navigate', { url: `${app.url}/` })
    await browser.wait('Fetch.requestPaused')
    await browser.until(`document.readyState === 'complete' && !document.querySelector('weft-island script')`)
    await browser.until(`[...document.querySelectorAll('tbody th')].map((e) => e.textContent.trim()).join(',') === 'Kettle'`)

    // Supersede the paused first stream before it ever responds by mounting 'extra'.
    await browser.eval(`window.__addExtraTopic()`)
    const waitExtraPaused = async () => {
      const end = Date.now() + 10_000
      while (Date.now() < end) {
        const hit = browser.events.find(
          (e) =>
            e.method === 'Fetch.requestPaused' &&
            e.sessionId === browser.session &&
            ((e.params as { request: { url: string } }).request.url.includes('topic=extra')),
        )
        if (hit) return hit
        await new Promise((r) => setTimeout(r, 20))
      }
      throw new Error('replacement GET /api/live with topic=extra was not paused within 10 s')
    }
    const extraPaused = await waitExtraPaused()
    const extraUrl = (extraPaused.params as { request: { url: string } }).request.url
    expect(new URL(extraUrl).searchParams.get('last')).toBeNull()
    await createProduct('Bowl')
    await browser.call(browser.session, 'Fetch.continueRequest', {
      requestId: (extraPaused.params as { requestId: string }).requestId,
    })
    await browser.call(browser.session, 'Fetch.disable')
    browser.events.length = 0

    await browser.until(`document.querySelector('.state')?.textContent?.trim() === 'Live 0'`)
    await browser.until(`[...document.querySelectorAll('tbody th')].map((e) => e.textContent.trim()).sort().join(',') === 'Bowl,Kettle'`)
    expect(await browser.eval<number>(`window.__getResets()`)).toBe(1)

    // Subsequent topic change after the stream has received `event: ready` (and still before any
    // business event has arrived on the open stream): hold the replacement GET /api/live with
    // 'more', commit a new product ('Mug') while the replacement GET is paused, then release it.
    // Because the first frame of the open stream sent `event: ready` with `id: <boot>-<n>`,
    // the replacement GET carries `last=<boot>-<n>`, calls `onReset` zero more times, and
    // replays `products.created` for 'Mug'.
    await browser.call(browser.session, 'Fetch.enable', {
      patterns: [{ urlPattern: '*/api/live*topic=more*', requestStage: 'Request' }],
    })
    await browser.eval(`window.__addMoreTopic()`)
    await browser.wait('Fetch.requestPaused')
    const paused = browser.events.find((e) => e.method === 'Fetch.requestPaused' && e.sessionId === browser.session)!
    const pausedUrl = (paused.params as { request: { url: string } }).request.url
    expect(new URL(pausedUrl).searchParams.get('last')).toBeTruthy()
    await createProduct('Mug')
    await browser.call(browser.session, 'Fetch.continueRequest', {
      requestId: (paused.params as { requestId: string }).requestId,
    })
    await browser.call(browser.session, 'Fetch.disable')
    await browser.until(`[...document.querySelectorAll('tbody th')].map((e) => e.textContent.trim()).sort().join(',') === 'Bowl,Kettle,Mug'`)
    expect(await browser.eval<number>(`window.__getResets()`)).toBe(1)

    // Creating a product over the API streams `products.created` and the live DataTable re-reads within 2 s.
    await createProduct('Lamp')
    await browser.until(`[...document.querySelectorAll('tbody th')].map((e) => e.textContent.trim()).sort().join(',') === 'Bowl,Kettle,Lamp,Mug'`)

    // Restart the server on the same address and database, create a fifth product before the browser reconnects,
    // and verify the new boot's `reset` event causes the table to re-read once reconnected.
    const addr = app.addr
    await app.stop()
    app = await startLiveApp(bin, ['-addr', addr, '-db', db, '-dist', dist])
    closers.push(() => app.stop())
    await createProduct('Teapot')
    await browser.until(`document.querySelector('.state')?.textContent?.trim() === 'Live 0'`)
    await browser.until(`[...document.querySelectorAll('tbody th')].map((e) => e.textContent.trim()).sort().join(',') === 'Bowl,Kettle,Lamp,Mug,Teapot'`)
    expect(await browser.eval<number>(`window.__getResets()`)).toBe(2)

    expect(browser.said(['error', 'warning', 'assert']).filter((m) => !m.endsWith('/favicon.ico') && !m.includes('ERR_CONNECTION_REFUSED') && !m.includes('ERR_INCOMPLETE_CHUNKED_ENCODING'))).toEqual([])
  })
})
