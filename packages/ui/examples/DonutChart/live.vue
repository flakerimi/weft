<script setup vapor lang="ts">
// Storage by kind, as files come in. In an app the amounts come from the server:
//   useLive('files', (e) => add((e.data as { kind: string; size: number })))
// The gallery has no /api/live, so a timer stands in.
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { DonutChart } from '@weft/ui'

const kinds = ['Images', 'Documents', 'Video']
const used = ref([420, 180, 260])
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => {
    const i = Math.floor(Math.random() * kinds.length)
    used.value = used.value.map((n, k) => (k === i ? n + 5 : n))
  }, 1000)
})
onUnmounted(() => clearInterval(timer))
const items = computed(() => kinds.map((label, i) => ({ label, value: used.value[i]! })))
const total = computed(() => `${used.value.reduce((a, b) => a + b, 0)} MB`)
</script>

<template>
  <DonutChart :items="items" label="Storage by kind" :total="total" :format="(v) => `${v} MB`" />
</template>
