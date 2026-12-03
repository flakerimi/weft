<script setup vapor lang="ts">
// A Page inside an AppShell, as an app's page is: the shell draws the main
// landmark, and the page its heading.
import AppShell from '../../../src/shell/AppShell.vue'
import Page from '../../../src/layout/Page.vue'
import type { NavItem } from '../../../src/navigation/nav.ts'

const items: NavItem[] = [{ label: 'Home', to: '/', icon: 'house' }]
</script>

<template>
  <AppShell :items="items" title="Acme" :persist="false">
    <Page title="Reports" description="What was sold.">
      <p class="inside">Page content</p>
    </Page>
  </AppShell>
</template>
