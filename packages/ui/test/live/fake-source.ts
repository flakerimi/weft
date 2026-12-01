// A stand-in for the browser's EventSource, installed with vi.stubGlobal by
// the live tests. It records every source made and lets a test play what
// GET /api/live sends: open, an event with its id, a drop the browser would
// reconnect from itself, and a failure (a non-200 answer) it never retries.

type Listener = (e: MessageEvent) => void

export class FakeSource {
  static made: FakeSource[] = []
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 2

  readonly url: string
  readyState = 0
  onopen: ((e: Event) => void) | null = null
  onerror: ((e: Event) => void) | null = null
  private listeners = new Map<string, Set<Listener>>()

  constructor(url: string | URL) {
    this.url = String(url)
    FakeSource.made.push(this)
  }

  /** The sources not closed. */
  static get open(): FakeSource[] {
    return FakeSource.made.filter((s) => s.readyState !== 2)
  }

  /** The last source made. */
  static get last(): FakeSource {
    const s = FakeSource.made[FakeSource.made.length - 1]
    if (!s) throw new Error('fake-source.ts: no EventSource was made; mount a user of useLive first.')
    return s
  }

  /** The topics and last= of this source's URL. */
  get query(): { topics: string[]; last: string | null } {
    const q = new URL(this.url, 'http://localhost').searchParams
    return { topics: q.getAll('topic'), last: q.get('last') }
  }

  /** The event types listened for. */
  get types(): string[] {
    return [...this.listeners].filter(([, set]) => set.size > 0).map(([t]) => t).sort()
  }

  addEventListener(type: string, fn: Listener): void {
    if (!this.listeners.has(type)) this.listeners.set(type, new Set())
    this.listeners.get(type)!.add(fn)
  }

  removeEventListener(type: string, fn: Listener): void {
    this.listeners.get(type)?.delete(fn)
  }

  close(): void {
    this.readyState = 2
  }

  /** The stream's answer came: 200, text/event-stream, with `event: ready` when `id` is given. */
  accept(id?: string): void {
    this.readyState = 1
    this.onopen?.(new Event('open'))
    if (id !== undefined) this.send('ready', id)
  }

  /** One frame: `event: <type>`, `id: <id>`, `data: <json>`. */
  send(type: string, id: string, data: unknown = {}): void {
    if (this.readyState === 2) throw new Error('fake-source.ts: a closed source got an event.')
    const e = new MessageEvent(type, { data: JSON.stringify(data), lastEventId: id })
    for (const fn of this.listeners.get(type) ?? []) fn(e)
  }

  /** The stream ended or the network went: the browser reconnects by itself, with Last-Event-ID. */
  drop(): void {
    this.readyState = 0
    this.onerror?.(new Event('error'))
  }

  /** The answer was not a 200 stream: the browser closes the source and never retries. */
  fail(): void {
    this.readyState = 2
    this.onerror?.(new Event('error'))
  }
}
