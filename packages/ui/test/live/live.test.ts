// useLive and useLiveSeries against a fake EventSource (fake-source.ts),
// which plays what GET /api/live sends: every frame with an id `<boot>-<n>`,
// events named `<topic>.<action>`, and one `reset` when the last id is from
// another boot or older than the server keeps. The page's one source is
// module state: each test unmounts every user, which closes it and leaves
// the module as it found it.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import LiveUser from '../fixtures/live/LiveUser.vue'
import type { LiveEvent } from '../../src/live/live.ts'
import { sessionEnded } from '../../src/session/session.ts'
import { mount } from '../mount.ts'
import { FakeSource } from './fake-source.ts'

vi.mock('../../src/session/session.ts', async (original) => ({
  ...(await original<typeof import('../../src/session/session.ts')>()),
  sessionEnded: vi.fn(async () => {}),
}))

/** Let what the mounts scheduled run: the source opens a microtask after them. */
async function flush() {
  for (let i = 0; i < 4; i++) {
    await nextTick()
    await Promise.resolve()
  }
}

let mounted: { unmount(): void }[] = []
let probe: ReturnType<typeof vi.fn>
function use(props: Record<string, unknown>) {
  // A Vapor app's root props are getters.
  const m = mount(LiveUser, Object.fromEntries(Object.entries(props).map(([k, v]) => [k, () => v])))
  let gone = false
  const user = {
    el: m.el,
    unmount() {
      if (!gone) m.unmount()
      gone = true
    },
  }
  mounted.push(user)
  return user
}
/** What the probe after a failure is answered with. */
function answer(status: number) {
  probe.mockImplementation(async () => new Response(status === 200 ? 'retry: 3000\n\n' : '{"error":{"message":"No."}}', { status }))
}

beforeEach(() => {
  FakeSource.made = []
  vi.stubGlobal('EventSource', FakeSource)
  probe = vi.fn()
  answer(503)
  vi.stubGlobal('fetch', probe)
  vi.mocked(sessionEnded).mockClear()
})
afterEach(async () => {
  for (const m of mounted) m.unmount()
  mounted = []
  await flush()
  expect(FakeSource.open, 'every source is closed once its last user has gone').toEqual([])
  vi.useRealTimers()
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('useLive', () => {
  it('shares one EventSource between two users on the page, and hands each only its own events', async () => {
    const products: LiveEvent[] = []
    const orders: LiveEvent[] = []
    use({ topic: 'products', got: (e: LiveEvent) => products.push(e) })
    use({ topic: 'orders', got: (e: LiveEvent) => orders.push(e) })
    expect(FakeSource.made, 'nothing opens before the mounts are done').toHaveLength(0)
    await flush()
    expect(FakeSource.made).toHaveLength(1)
    const s = FakeSource.last
    expect(s.url.startsWith('/api/live?')).toBe(true)
    expect(s.query).toEqual({ topics: ['orders', 'products'], last: null })
    s.accept()
    s.send('products.created', 'b1-7', { id: 3 })
    s.send('orders.deleted', 'b1-8', { id: 9 })
    s.send('products.changed', 'b1-9', { count: 2 })
    expect(products).toEqual([
      { id: 7, name: 'products.created', topic: 'products', data: { id: 3 } },
      { id: 9, name: 'products.changed', topic: 'products', data: { count: 2 } },
    ])
    expect(orders).toEqual([{ id: 8, name: 'orders.deleted', topic: 'orders', data: { id: 9 } }])
  })

  it("listens for a store's four actions on a topic, and for one name on <topic>.<action>", async () => {
    const got: string[] = []
    use({ topic: ['products', 'sales.recorded'], got: (e: LiveEvent) => got.push(e.name) })
    await flush()
    const s = FakeSource.last
    expect(s.query.topics).toEqual(['products', 'sales'])
    expect(s.types).toEqual(['products.changed', 'products.created', 'products.deleted', 'products.updated', 'ready', 'reset', 'sales.recorded'])
    s.accept('b1-0')
    s.send('sales.recorded', 'b1-1', { value: 4 })
    s.send('sales.refunded', 'b1-2', { value: 1 })
    expect(got).toEqual(['sales.recorded'])
  })

  it('sets the cursor from event: ready on the first frame so a topic change before any business event carries last=, and calls onReset once if a replacement ever connects without a cursor', async () => {
    const resets: number[] = []
    const a = use({ topic: 'products', reset: () => resets.push(1) })
    await flush()
    FakeSource.last.accept('b1-0')

    // Adding a topic before any business event carries last=b1-0 from the ready frame.
    const b = use({ topic: 'orders', reset: () => resets.push(2) })
    await flush()
    expect(FakeSource.made).toHaveLength(2)
    expect(FakeSource.last.query).toEqual({ topics: ['orders', 'products'], last: 'b1-0' })
    FakeSource.last.accept('b1-0')
    expect(resets).toEqual([])

    // Unmount all to reset module state, then test the first stream superseded before any response or cursor.
    a.unmount()
    b.unmount()
    await flush()

    use({ topic: 'products', reset: () => resets.push(1) })
    await flush()
    // Superseded before the first stream receives its response or ready frame:
    use({ topic: 'orders', reset: () => resets.push(2) })
    await flush()
    expect(FakeSource.last.query).toEqual({ topics: ['orders', 'products'], last: null })
    FakeSource.last.accept('b1-0')
    // Even if the browser reconnects that replacement source later, onReset was called once per subscriber.
    FakeSource.last.drop()
    FakeSource.last.accept('b1-0')
    expect(resets).toEqual([1, 2])
  })

  it('reopens with last= set to the last id seen when a topic is added or removed, and only then', async () => {
    const a = use({ topic: 'products' })
    await flush()
    const first = FakeSource.last
    first.accept()
    first.send('products.created', 'b1-7', { id: 1 })

    // The same topic again: the source stays.
    const same = use({ topic: 'products' })
    await flush()
    expect(FakeSource.made).toHaveLength(1)

    // A new topic: a new source, asking for what was missed since b1-7.
    const b = use({ topic: 'orders' })
    await flush()
    expect(FakeSource.made).toHaveLength(2)
    expect(first.readyState).toBe(2)
    expect(FakeSource.last.query).toEqual({ topics: ['orders', 'products'], last: 'b1-7' })
    FakeSource.last.accept()
    FakeSource.last.send('orders.updated', 'b1-9', { id: 2 })

    // A drop the browser reconnects from itself: it sends Last-Event-ID, so no new source.
    FakeSource.last.drop()
    await flush()
    expect(FakeSource.made).toHaveLength(2)
    expect(probe).not.toHaveBeenCalled()

    // The topic's last user goes: back to one topic, from b1-9.
    b.unmount()
    await flush()
    expect(FakeSource.made).toHaveLength(3)
    expect(FakeSource.last.query).toEqual({ topics: ['products'], last: 'b1-9' })
    same.unmount()
    await flush()
    expect(FakeSource.made).toHaveLength(3)
    a.unmount()
    await flush()
    expect(FakeSource.open).toEqual([])
  })

  it('calls every onReset on reset, and on with nothing; the reset id is the new last', async () => {
    const resets = [0, 0]
    const got: LiveEvent[] = []
    use({ topic: 'products', got: (e: LiveEvent) => got.push(e), reset: () => resets[0]!++ })
    use({ topic: 'orders', reset: () => resets[1]!++ })
    await flush()
    FakeSource.last.accept()
    FakeSource.last.send('reset', 'b2-40')
    expect(resets).toEqual([1, 1])
    expect(got).toEqual([])
    use({ topic: 'users' })
    await flush()
    expect(FakeSource.last.query.last).toBe('b2-40')
  })

  it('says whether it is connected', async () => {
    const m = use({ topic: 'products' })
    const p = () => m.el.querySelector('.live')!.getAttribute('data-connected')
    await flush()
    expect(p()).toBe('false')
    FakeSource.last.accept()
    await nextTick()
    expect(p()).toBe('true')
    FakeSource.last.drop()
    await nextTick()
    expect(p()).toBe('false')
    FakeSource.last.accept()
    await nextTick()
    expect(p()).toBe('true')
  })

  it.each([401, 403])('on a %i calls sessionEnded once and stops', async (status) => {
    vi.useFakeTimers()
    answer(status)
    use({ topic: 'products' })
    await flush()
    FakeSource.last.fail()
    await vi.advanceTimersByTimeAsync(0)
    expect(probe).toHaveBeenCalledTimes(1)
    expect(probe.mock.calls[0]![0]).toBe('/api/live?topic=products')
    expect(sessionEnded).toHaveBeenCalledTimes(1)
    await vi.advanceTimersByTimeAsync(60_000)
    expect(FakeSource.made).toHaveLength(1)
    expect(sessionEnded).toHaveBeenCalledTimes(1)
    // Stopped for the page, even for a topic added later.
    use({ topic: 'orders' })
    await flush()
    expect(FakeSource.made).toHaveLength(1)
  })

  it('reopens after any other failure, such as a 503 past the stream cap, after 1, 2, 4, then 8 s, with last=', async () => {
    vi.useFakeTimers()
    use({ topic: 'products' })
    await flush()
    FakeSource.last.accept()
    FakeSource.last.send('products.updated', 'b1-12', { id: 1 })
    const waits: number[] = []
    for (let i = 0; i < 5; i++) {
      const before = FakeSource.made.length
      FakeSource.last.fail()
      await vi.advanceTimersByTimeAsync(0)
      let waited = 0
      while (FakeSource.made.length === before && waited < 20_000) {
        await vi.advanceTimersByTimeAsync(250)
        waited += 250
      }
      waits.push(waited)
      expect(FakeSource.last.query).toEqual({ topics: ['products'], last: 'b1-12' })
    }
    expect(waits).toEqual([1000, 2000, 4000, 8000, 8000])
    expect(sessionEnded).not.toHaveBeenCalled()
    // Once a stream is open again, the next failure waits 1 s again.
    FakeSource.last.accept()
    const before = FakeSource.made.length
    FakeSource.last.fail()
    await vi.advanceTimersByTimeAsync(999)
    expect(FakeSource.made).toHaveLength(before)
    await vi.advanceTimersByTimeAsync(1)
    expect(FakeSource.made).toHaveLength(before + 1)
  })

  it('reopens after a failure whose probe cannot reach the server, and after one that finds the stream open', async () => {
    vi.useFakeTimers()
    use({ topic: 'products' })
    await flush()
    probe.mockImplementation(async () => {
      throw new TypeError('Failed to fetch')
    })
    FakeSource.last.fail()
    await vi.advanceTimersByTimeAsync(1000)
    expect(FakeSource.made).toHaveLength(2)
    answer(200)
    FakeSource.last.fail()
    await vi.advanceTimersByTimeAsync(2000)
    expect(FakeSource.made).toHaveLength(3)
    expect(sessionEnded).not.toHaveBeenCalled()
  })

  it('stops on a 404 (an undeclared topic, or LIVE=off) and says so once', async () => {
    vi.useFakeTimers()
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    answer(404)
    use({ topic: 'nope' })
    await flush()
    FakeSource.last.fail()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(FakeSource.made).toHaveLength(1)
    expect(sessionEnded).not.toHaveBeenCalled()
    expect(warn).toHaveBeenCalledTimes(1)
    expect(String(warn.mock.calls[0]![0])).toMatch(/^useLive: GET \/api\/live\?topic=nope answered 404;/)
  })

  it('cancels a wait for a reopen when the last user goes', async () => {
    vi.useFakeTimers()
    const m = use({ topic: 'products' })
    await flush()
    FakeSource.last.fail()
    await vi.advanceTimersByTimeAsync(0)
    m.unmount()
    await vi.advanceTimersByTimeAsync(20_000)
    expect(FakeSource.made).toHaveLength(1)
  })

  it('does nothing without a window', async () => {
    const { useLive } = await import('../../src/live/live.ts')
    const win = globalThis.window
    // @ts-expect-error: the server has no window.
    delete globalThis.window
    try {
      const { connected } = useLive('products', () => {})
      expect(connected.value).toBe(false)
    } finally {
      globalThis.window = win
    }
    await flush()
    expect(FakeSource.made).toHaveLength(0)
  })
})

describe('useLiveSeries', () => {
  it('keeps the last max points, skipping events pick answers null for', async () => {
    const m = use({ topic: 'sales.recorded', series: true, max: 3 })
    const shown = () => m.el.querySelector('.live')!.textContent
    await flush()
    const s = FakeSource.last
    s.accept()
    for (const [i, value] of [1, 2, null, 3, 4, 5].entries()) s.send('sales.recorded', `b1-${i + 1}`, { value })
    await nextTick()
    expect(shown()).toBe('3,4,5')
  })

  it('keeps 100 points by default, each with its time', async () => {
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-11-30T12:00:00Z'))
    const m = use({ topic: 'sales.recorded', series: true })
    await flush()
    for (let i = 1; i <= 120; i++) FakeSource.last.send('sales.recorded', `b1-${i}`, { value: i })
    await nextTick()
    const values = m.el.querySelector('.live')!.textContent!.split(',').map(Number)
    expect(values).toHaveLength(100)
    expect(values[0]).toBe(21)
    expect(values[99]).toBe(120)
    expect(Number(m.el.querySelector('.live')!.getAttribute('data-t'))).toBe(Date.parse('2026-11-30T12:00:00Z'))
  })
})
