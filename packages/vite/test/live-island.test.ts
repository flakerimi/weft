// @vitest-environment happy-dom
// The live island hydrates the server's markup in place, with no mismatch
// warning, and opens the page's one stream only once it has mounted: none
// while its code is on its way, then one EventSource for the union of the
// topics its live table, useLive and useLiveSeries use. The server half is
// live-island-ssr.test.ts.
import { afterEach, expect, it, vi } from 'vitest'
import type { Component } from 'vue'
import { startIslands } from '../src/island-runtime.ts'
import Live from './fixtures/live-island/components/Live.vue'
import { liveIsland } from './fixtures/live-island/markup.ts'
// What a live DataTable loads on demand, taken as fetched, so the test need not wait on the module loader.
import '../../ui/src/live/load.ts'

const settle = () => new Promise((r) => setTimeout(r, 0))

afterEach(() => {
  document.body.innerHTML = ''
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

it('hydrates a live table and series with no mismatch, and opens one stream only once mounted', async () => {
  const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
  const error = vi.spyOn(console, 'error').mockImplementation(() => {})
  const made: { url: string; hydrated: boolean }[] = []
  class Source {
    readyState = 0
    onopen: (() => void) | null = null
    onerror: (() => void) | null = null
    constructor(readonly url: string) {
      // The island's props script goes when it hydrates: a stream opened before then would show it still there.
      made.push({ url, hydrated: document.querySelector('weft-island script') === null })
    }
    addEventListener() {}
    close() {
      this.readyState = 2
    }
  }
  vi.stubGlobal('EventSource', Source)
  vi.stubGlobal(
    'fetch',
    vi.fn(async (url: string) => {
      if (url !== '/api/products') throw new Error(`unexpected ${url}`)
      return new Response(JSON.stringify({ items: [{ id: 1, name: 'Lamp' }], total: 1 }), { headers: { 'content-type': 'application/json' } })
    }),
  )
  document.body.innerHTML = `<main>${liveIsland}</main>`
  const island = document.querySelector('weft-island')!
  const kept = Array.from(island.querySelectorAll('*')).filter(
    (e) => e.tagName !== 'SCRIPT' && !e.closest('tbody') && !(e instanceof SVGElement && !(e instanceof SVGSVGElement)),
  )
  let wake!: () => void
  const late = new Promise<Component>((resolve) => (wake = () => resolve(Live as Component)))
  startIslands({ Live: () => late })
  await settle()
  await settle()
  expect(made, 'no stream while the island is not mounted').toEqual([])

  wake()
  for (let i = 0; i < 4; i++) await settle()
  expect(island.querySelector('script')).toBeNull()
  for (const el of kept) expect(el.isConnected, el.outerHTML).toBe(true)
  expect(warn).not.toHaveBeenCalled()
  expect(error).not.toHaveBeenCalled()
  expect(made).toEqual([{ url: '/api/live?topic=products&topic=sales', hydrated: true }])
  expect([...island.querySelectorAll('tbody th')].map((th) => th.textContent!.trim())).toEqual(['Lamp'])
  expect(island.querySelector('.state')!.textContent).toBe('Waiting 0')
})
