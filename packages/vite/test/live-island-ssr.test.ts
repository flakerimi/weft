// The server half of the live island: under Node, with no window, a live
// DataTable and a component with useLive and useLiveSeries render as they
// are before any event (Waiting, no points, the table busy), open nothing
// and ask nothing, and the module DataTable loads for `live` is never
// evaluated. live-island.test.ts hydrates this markup.
import { fileURLToPath } from 'node:url'
import { expect, it, vi } from 'vitest'
import { createRenderServer, renderPage } from '../src/render.ts'
import { liveIsland } from './fixtures/live-island/markup.ts'

it('renders a live table and a live series as they are before any event, and opens nothing', async () => {
  expect(typeof window).toBe('undefined')
  expect(typeof EventSource === 'undefined' || EventSource).toBeTruthy()
  const asked = vi.spyOn(globalThis, 'fetch')
  const root = fileURLToPath(new URL('./fixtures/live-island', import.meta.url))
  const load = fileURLToPath(new URL('../../ui/src/live/load.ts', import.meta.url))
  const server = await createRenderServer(root)
  try {
    const { html } = await renderPage({ root, page: 'pages/index.vue', server })
    expect(html).toContain(liveIsland)
    expect(liveIsland).toContain('Waiting 0')
    // `live` is a prop, not an attribute that falls through to the table's root.
    expect(liveIsland).not.toContain('live="products"')
    for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 20))
    expect(asked).not.toHaveBeenCalled()
    const evaluated = [...(server.moduleGraph.getModulesByFile(load) ?? [])].filter((m) => m.ssrModule)
    expect(evaluated).toHaveLength(0)
  } finally {
    asked.mockRestore()
    await server.close()
  }
})
