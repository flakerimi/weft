<script setup vapor lang="ts">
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
