<script setup vapor lang="ts">
import { Island } from '@weft/ui'
import LateChart from '../components/LateChart.vue'
</script>

<template>
  <main><Island when="load" :component="LateChart" /></main>
</template>
