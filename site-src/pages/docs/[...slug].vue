<script lang="ts">
import { contentPaths } from 'virtual:weft/content'

export const getPaths = async () => contentPaths('docs').filter(({ slug }) => slug)
</script>

<script setup vapor lang="ts">
// A docs page: content/docs/<slug>.md, with the docs' sidebar in the order of
// their `order`, the page's headings as "On this page", and links to the
// pages before and after it. Everything is drawn at build time: the page
// ships no script, except a copy button for a one-line command marked `copy`.
// On a narrow screen the sidebar is a drawer the header's Menu button opens,
// through the HTML popover attribute, so that works without JavaScript too.
import { Breadcrumb, Island, Link, useHead, type BreadcrumbItem } from '@weft/ui'
import { useContent } from 'virtual:weft/content'
import '@weft/vite/code.css'
import '../../styles/docs.css'
import CopyCommand from '../../components/CopyCommand.vue'
import DocsFrame from '../../components/DocsFrame.vue'
import { sectionLabel } from '../../docs/sections.ts'

const props = defineProps<{ slug: string }>()
const page = useContent('docs', props.slug)
// A table scrolls inside a container of its own on a narrow screen, keeping its table semantics.
const html = (part: { html: string }) => part.html.replaceAll('<table>', '<div class="docs-table"><table>').replaceAll('</table>', '</table></div>')
// A copy block is one command, shown and copied by the landing page's CopyCommand island.
for (const part of page.parts) {
  if ('code' in part && part.code.trim().includes('\n')) {
    throw new Error(`docs: ${page.file} has a copy block of several lines; mark only one-line commands copy.`)
  }
}
useHead({ title: `${page.frontmatter.title} — Weft docs`, description: page.frontmatter.description })

const crumbs: BreadcrumbItem[] = [
  { label: 'Docs', to: '/docs' },
  ...(page.slug.includes('/') ? [{ label: sectionLabel(page.slug, page.frontmatter.side) }] : []),
  { label: page.frontmatter.title },
]
</script>

<template>
  <DocsFrame :path="page.path">
    <template #header>
      <Breadcrumb :items="crumbs" />
      <h1 class="docs-title">{{ page.frontmatter.title }}</h1>
      <p class="docs-lead">{{ page.frontmatter.description }}</p>
    </template>
    <div class="docs-body">
      <nav v-if="page.toc.length" class="docs-toc" aria-label="On this page">
        <p>On this page</p>
        <ul>
          <li v-for="entry in page.toc" :key="entry.id" :data-depth="entry.depth">
            <Link :to="`#${entry.id}`">{{ entry.text }}</Link>
          </li>
        </ul>
      </nav>
      <article class="docs-prose">
        <template v-for="(part, i) in page.parts" :key="i">
          <Island v-if="'code' in part" when="idle" :component="CopyCommand" :props="{ command: part.code.trim() }" />
          <div v-else v-html="html(part)" />
        </template>
      </article>
      <nav v-if="page.prev || page.next" class="docs-pager" aria-label="Previous and next">
        <Link v-if="page.prev" :to="page.prev.path" rel="prev">
          <span>Previous</span>{{ page.prev.title }}
        </Link>
        <Link v-if="page.next" :to="page.next.path" rel="next">
          <span>Next</span>{{ page.next.title }}
        </Link>
      </nav>
    </div>
  </DocsFrame>
</template>
