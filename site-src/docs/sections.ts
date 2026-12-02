import type { ContentLink } from '@weft/vite'
import { useCollection, useContent } from 'virtual:weft/content'

const sections = {
  start: { title: 'Start', nav: 'Getting started' },
  weft: { title: 'Weft, the frontend', nav: 'Weft guides' },
  warp: { title: 'Warp, the backend', nav: 'Warp guides' },
  shared: { title: 'Shared guides', nav: 'Shared guides' },
  reference: { title: 'Reference', nav: 'Reference' },
} as const

type Section = keyof typeof sections

export function docSection(slug: string, side: unknown): Section {
  if (slug.startsWith('getting-started/')) return 'start'
  if (!slug.startsWith('guides/')) return 'reference'
  if (side === undefined) return 'shared'
  if (side === 'weft' || side === 'warp') return side
  throw new Error(`content/docs/${slug}.md has an unknown side; use weft or warp.`)
}

export function sectionLabel(slug: string, side: unknown) {
  return sections[docSection(slug, side)].nav
}

// The landing cards and every sidebar use the same membership and collection order.
export function docsSections() {
  const pages: Record<Section, ContentLink[]> = { start: [], weft: [], warp: [], shared: [], reference: [] }
  for (const doc of useCollection('docs')) {
    if (!doc.slug) continue
    const side = doc.slug.startsWith('guides/') ? useContent('docs', doc.slug).frontmatter.side : undefined
    pages[docSection(doc.slug, side)].push(doc)
  }
  return (Object.keys(sections) as Section[])
    .filter((id) => pages[id].length)
    .map((id) => ({ id, ...sections[id], pages: pages[id] }))
}
