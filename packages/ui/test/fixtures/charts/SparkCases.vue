<script setup vapor lang="ts">
import { ref } from 'vue'
import Sparkline from '../../../src/charts/Sparkline.vue'

const props = withDefaults(defineProps<{ values?: number[]; area?: boolean }>(), { values: () => [3, 7, 5, 9] })
const data = ref([...props.values])
defineExpose({ add: (v: number) => data.value.push(v) })
</script>

<template>
  <Sparkline :values="data" label="Sign-ups this week" :area="area" />
</template>
