<script setup vapor lang="ts">
// A page of an app, drawn on the server: the shell, and the Page inside it.
import { AppShell, Page, type NavItem } from '@weft/ui'

const items: NavItem[] = [{ label: 'Home', to: '/', icon: 'house' }]
</script>

<template>
  <AppShell :items="items" title="Acme" :persist="false">
    <Page title="Reports" description="What was sold.">
      <p class="inside">Page content</p>
    </Page>
  </AppShell>
</template>
