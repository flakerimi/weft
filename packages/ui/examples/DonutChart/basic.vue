<script setup vapor lang="ts">
import { DonutChart } from '@weft/ui'

const channels = [
  { label: 'Online', value: 310 },
  { label: 'In store', value: 130 },
  { label: 'Phone', value: 60 },
]
</script>

<template>
  <DonutChart :items="channels" label="Orders by channel" total="500 orders" />
</template>
