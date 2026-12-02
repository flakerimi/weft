<script setup vapor lang="ts">
import { Button, NavigationMenu, Page, type NavItem } from '@weft/ui'
import { useContent } from 'virtual:weft/content'
import SiteHeader from './SiteHeader.vue'
import SiteFooter from './SiteFooter.vue'
import { docsSections } from '../docs/sections.ts'
import '../styles/fonts.css'
import '../styles/shell.css'

const props = defineProps<{ path: string }>()
const home = useContent('docs', '')
const sections = docsSections()
const items: NavItem[][] = [
  [{ label: home.frontmatter.title, to: home.path, active: props.path === home.path }],
  ...sections.map((group): NavItem[] => [
    { type: 'label', label: group.nav },
    ...group.pages.map((doc) => ({ label: doc.title, to: doc.path, active: doc.path === props.path })),
  ]),
]
</script>

<template>
  <div class="site">
    <SiteHeader current="docs" :path="path" menu="docs-nav" />
    <div class="docs">
      <aside id="docs-nav" class="docs-nav" popover>
        <Button class="site-menu docs-close" variant="ghost" tone="neutral" size="sm" popovertarget="docs-nav" popovertargetaction="hide">Close</Button>
        <NavigationMenu :items="items" orientation="vertical" label="Docs" />
      </aside>
      <Page id="main" class="docs-page">
        <template #header><slot name="header" /></template>
        <slot :sections="sections" />
      </Page>
    </div>
    <SiteFooter />
  </div>
</template>
