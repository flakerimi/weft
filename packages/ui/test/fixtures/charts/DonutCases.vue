<script setup vapor lang="ts">
import { ref } from 'vue'
import DonutChart from '../../../src/charts/DonutChart.vue'

const props = withDefaults(defineProps<{ items?: { label: string; value: number }[]; total?: string }>(), { items: undefined, total: undefined })
const data = ref(props.items ?? [{ label: 'Online', value: 75 }, { label: 'Store', value: 25 }])
/** Change a slice in place, as live data does. */
function set(i: number, value: number) {
  data.value[i]!.value = value
}
defineExpose({ set })
</script>

<template>
  <DonutChart :items="data" label="Orders by channel" :total="total" />
</template>
