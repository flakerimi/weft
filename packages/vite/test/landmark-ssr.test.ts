// A document has one <main>. An AppShell draws it, so a Page inside one draws
// a <div> and keeps its h1 (it drew a second <main> inside the first). An
// island is hydrated as an app of its own, which knows of no shell around
// it: what the server draws for it must be what the browser will, or the
// hydration would not match.
import { fileURLToPath } from 'node:url'
import { expect, it } from 'vitest'
import { renderPage } from '../src/render.ts'

const root = fileURLToPath(new URL('./fixtures/landmark', import.meta.url))
const mains = (html: string) => html.match(/<main[\s>]/g)?.length ?? 0

it('draws one main for a Page inside an AppShell, and the page keeps its h1', async () => {
  expect(typeof window).toBe('undefined')
  const { html } = await renderPage({ root, page: 'pages/index.vue' })
  expect(mains(html)).toBe(1)
  expect(html).toMatch(/<main class="weft-app-shell__main">\s*(<!--[^>]*-->\s*)*<div class="weft-page">/)
  expect(html).toMatch(/<h1 class="weft-page__title">Reports<\/h1>/)
})

it('draws one main when the shell and the Page are one island', async () => {
  const { html } = await renderPage({ root, page: 'pages/screen.vue' })
  expect(mains(html)).toBe(1)
  expect(html).toContain('<weft-island data-id="Screen"')
  expect(html).toMatch(/<div class="weft-page">/)
})

it('draws an island its own Page as the browser will, a main, though a shell on the server is round it', async () => {
  // The island hydrates alone, with no shell above it, and draws a <main>:
  // the server draws the same, so the two match.
  const { html } = await renderPage({ root, page: 'pages/island.vue' })
  const island = html.slice(html.indexOf('<weft-island data-id="Reports"'), html.indexOf('</weft-island>'))
  expect(island).toMatch(/<main class="weft-page">/)
})
