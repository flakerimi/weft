<script setup vapor lang="ts">
import { FeatureGrid, Link, Stack, useHead } from '@weft/ui'
import { useContent } from 'virtual:weft/content'
import DocsFrame from '../../components/DocsFrame.vue'

const page = useContent('docs', '')
useHead({ title: `${page.frontmatter.title} — Weft`, description: page.frontmatter.description })
const introductions: Record<string, string> = {
  start: 'Install the CLI, make an app, then add your first page and Go route.',
  weft: 'Build with Vue components that adapt to their container. Weft renders pages at build time and loads JavaScript for interactive islands.',
  warp: 'Serve the pages and a typed API from one Go binary. Add database records, authentication, mail and live updates as your app needs them.',
  reference: 'Look up commands, flags and package APIs, or see what is planned next.',
}
</script>

<template>
  <DocsFrame :path="page.path">
    <template #header>
      <h1 class="docs-title">{{ page.frontmatter.title }}</h1>
      <p id="what-weft-is" class="docs-lead">Build a Go and Vue app, from the first page to a single deployable binary. The CLI installs Weft’s frontend packages in your app. Go fetches Warp from GitHub.</p>
    </template>
    <template #default="{ sections }">
      <Stack id="where-to-start" :gap="8">
        <FeatureGrid
          v-for="group in sections"
          :key="group.id"
          :data-docs-group="group.id"
          :title="group.title"
          :description="introductions[group.id]"
          :items="group.pages.map((doc) => ({ title: doc.title, to: doc.path, description: group.id === 'start' ? doc.description : undefined }))"
        />
        <p id="an-example-app">The example in <code>examples/shop</code> puts login, a live products table and editing together. Run it with <code>scripts/shop.sh</code>.</p>
        <p id="this-site">This site uses Weft. Within 1.x, an app keeps working across updates. Building with an agent? See the <Link to="/skills">skills</Link> or the <Link to="/llms.txt">index for agents</Link>.</p>
      </Stack>
    </template>
  </DocsFrame>
</template>
