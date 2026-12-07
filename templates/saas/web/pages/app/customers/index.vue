<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import Workspace from '../../../components/Workspace.vue'
import { appName } from '../../../shop.ts'
useHead({ title: 'Customers' })
</script>

<template>
  <div data-weft-surface="app"><Island when="load" :component="Workspace" :props="{ name: appName, section: 'customers' }" /></div>
</template>
