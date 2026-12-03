<script setup vapor lang="ts">
// The same shell, drawn on the server, round an island that draws the Page.
import { AppShell, Island, type NavItem } from '@weft/ui'
import Reports from '../components/Reports.vue'

const items: NavItem[] = [{ label: 'Home', to: '/', icon: 'house' }]
</script>

<template>
  <AppShell :items="items" title="Acme" :persist="false">
    <Island when="load" :component="Reports" />
  </AppShell>
</template>
