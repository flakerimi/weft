// DataTable's `live`: on an event of its topics, or a reset, it reads the
// page it shows again, at most once per 300 ms, keeping the page, sort,
// search and selection, and without the busy state a first read shows. The
// stream is the fake EventSource of fake-source.ts.
import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest'
import DataTableCases, { type Product } from '../fixtures/data/DataTableCases.vue'
import { registerIcon } from '../../src/basics/icons.ts'
import type { TableQuery, TableResult } from '../../src/data/table.ts'
import { mount } from '../mount.ts'
import { settle } from '../overlays/helpers.ts'
import { FakeSource } from './fake-source.ts'
// What live loads on demand, taken as fetched, as it is once a live table on the page has asked.
import '../../src/live/load.ts'

beforeAll(() => {
  for (const name of ['plus', 'pencil', 'trash']) registerIcon(name, '<path d="M0 0"/>')
})

const fn = <F,>(f: F) => () => f

let rows: Product[]
let list: ReturnType<typeof vi.fn>
let hold: Promise<void> | null
let unmount: (() => void) | undefined

beforeEach(() => {
  FakeSource.made = []
  vi.stubGlobal('EventSource', FakeSource)
  rows = Array.from({ length: 25 }, (_, i) => ({ id: i + 1, name: `Item ${String(i + 1).padStart(2, '0')}`, price: i, sale: null, status: 'live' }))
  hold = null
  list = vi.fn(async (q: TableQuery): Promise<TableResult<Product>> => {
    if (hold) await hold
    const sorted = [...rows].sort((a, b) => (q.sort === '-name' ? b.name.localeCompare(a.name) : a.name.localeCompare(b.name)))
    const start = (q.page - 1) * q.per_page
    return { items: sorted.slice(start, start + q.per_page), total: sorted.length }
  })
})
afterEach(async () => {
  vi.useRealTimers()
  unmount?.()
  unmount = undefined
  await settle()
  expect(FakeSource.open, 'the source closes with its last user').toEqual([])
  vi.unstubAllGlobals()
  document.body.innerHTML = ''
})

async function table(props: Record<string, unknown> = {}) {
  const m = mount(DataTableCases, {
    resource: fn({ list }),
    selectable: fn(true),
    ...Object.fromEntries(Object.entries(props).map(([k, v]) => [k, fn(v)])),
  })
  unmount = m.unmount
  await settle()
  await settle()
  return m
}

const names = (el: HTMLElement) => [...el.querySelectorAll('tbody th')].map((th) => th.textContent!.trim())

describe('DataTable live', () => {
  it('reads its page again once for a burst of 5 events, keeping the page, sort and selection', async () => {
    const m = await table({ live: 'products' })
    expect(FakeSource.made).toHaveLength(1)
    expect(FakeSource.last.query).toEqual({ topics: ['products'], last: null })
    FakeSource.last.accept()

    // Page 2, sorted by name descending, one row chosen.
    m.exposed.page = 2
    m.exposed.sort = '-name'
    await settle()
    const box = m.el.querySelector<HTMLInputElement>('tbody input[type="checkbox"]')!
    box.click()
    await settle()
    expect(m.exposed.selected).toEqual([15])
    list.mockClear()

    vi.useFakeTimers()
    rows.push({ id: 26, name: 'Item 99', price: 1, sale: null, status: 'live' })
    for (let i = 1; i <= 5; i++) FakeSource.last.send('products.created', `b1-${i}`, { id: 26 })
    await vi.advanceTimersByTimeAsync(299)
    expect(list).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(list).toHaveBeenCalledTimes(1)
    expect(list.mock.calls[0]![0]).toEqual({ page: 2, per_page: 10, sort: '-name' })
    await vi.advanceTimersByTimeAsync(2000)
    expect(list).toHaveBeenCalledTimes(1)
    vi.useRealTimers()
    await settle()
    expect(m.exposed.page).toBe(2)
    expect(m.exposed.sort).toBe('-name')
    expect(m.exposed.selected).toEqual([15])
    expect(names(m.el)[0]).toBe('Item 16')
  })

  it('reads again at most once per 300 ms while events keep coming', async () => {
    await table({ live: 'products' })
    list.mockClear()
    vi.useFakeTimers()
    for (let t = 0; t < 1000; t += 50) {
      FakeSource.last.send('products.updated', `b1-${t}`, { id: 1 })
      await vi.advanceTimersByTimeAsync(50)
    }
    await vi.advanceTimersByTimeAsync(300)
    expect(list.mock.calls.length).toBeGreaterThanOrEqual(3)
    expect(list.mock.calls.length).toBeLessThanOrEqual(4)
  })

  it('reads again once on reset', async () => {
    await table({ live: 'products' })
    list.mockClear()
    vi.useFakeTimers()
    FakeSource.last.send('reset', 'b2-1')
    await vi.advanceTimersByTimeAsync(300)
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('does not dim its rows or announce loading while it reads again', async () => {
    const m = await table({ live: 'products' })
    let release!: () => void
    hold = new Promise((r) => (release = r))
    vi.useFakeTimers()
    FakeSource.last.send('products.deleted', 'b1-1', { id: 3 })
    await vi.advanceTimersByTimeAsync(300)
    expect(list).toHaveBeenCalledTimes(2)
    const root = m.el.querySelector('.weft-table')!
    expect(root.hasAttribute('data-loading')).toBe(false)
    expect(m.el.querySelector('[role="status"]')!.textContent).toBe('')
    release()
    await vi.advanceTimersByTimeAsync(0)
  })

  it('listens to several topics, and ignores the events of others', async () => {
    await table({ live: ['products', 'orders'] })
    expect(FakeSource.last.query.topics).toEqual(['orders', 'products'])
    list.mockClear()
    vi.useFakeTimers()
    FakeSource.last.send('orders.created', 'b1-1', { id: 1 })
    await vi.advanceTimersByTimeAsync(300)
    expect(list).toHaveBeenCalledTimes(1)
  })

  it('coalesces notifications while a slow quiet read is in flight, renders its answer while events keep arriving, and schedules one trailing refresh', async () => {
    const m = await table({ live: 'products' })
    expect(names(m.el)[0]).toBe('Item 01')

    list.mockImplementation(async (q: TableQuery): Promise<TableResult<Product>> => {
      const sorted = [...rows].sort((a, b) => (q.sort === '-name' ? b.name.localeCompare(a.name) : a.name.localeCompare(b.name)))
      const start = (q.page - 1) * q.per_page
      const snapshot = { items: sorted.slice(start, start + q.per_page), total: sorted.length }
      await new Promise((r) => setTimeout(r, 550))
      return snapshot
    })
    list.mockClear()

    vi.useFakeTimers()
    const seenMidway: string[] = []
    for (let i = 1; i <= 10; i++) {
      rows[0] = { ...rows[0]!, name: `Item 00-v${i}` }
      FakeSource.last.send('products.updated', `b1-${i}`, { id: 1 })
      await vi.advanceTimersByTimeAsync(300)
      seenMidway.push(names(m.el)[0]!)
    }
    // While events 1..10 arrived every 300 ms and each read took 550 ms, completed reads rendered their changed rows instead of starving on 'Item 01'.
    expect(seenMidway.some((s) => s.startsWith('Item 00-v'))).toBe(true)
    // Let the in-flight read and its single trailing 300 ms refresh finish.
    await vi.advanceTimersByTimeAsync(2000)
    expect(names(m.el)[0]).toBe('Item 00-v10')
  })

  it('opens no stream without live', async () => {
    await table()
    expect(FakeSource.made).toHaveLength(0)
  })
})
