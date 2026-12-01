<script setup vapor lang="ts">
// Draws its chart only once mounted, in the browser: the server draws nothing of it.
import { onMounted, ref } from 'vue'
import Sparkline from '@weft/ui/charts/Sparkline.vue'

const shown = ref(false)
onMounted(() => (shown.value = true))
</script>

<template>
  <div class="late-chart"><Sparkline v-if="shown" :values="[1, 3, 2]" label="Load" /></div>
</template>
