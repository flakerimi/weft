<script setup vapor lang="ts">
// One user of useLive, or of useLiveSeries with `series`, for live.test.ts.
import { useLive, useLiveSeries, type LiveEvent } from '../../../src/index.ts'

const props = defineProps<{
  topic: string | string[]
  got?: (e: LiveEvent) => void
  reset?: () => void
  series?: boolean
  max?: number
}>()

const { connected } = useLive(props.topic, (e) => props.got?.(e), { onReset: () => props.reset?.() })
const series = props.series
  ? useLiveSeries(String(props.topic), (e) => {
      const v = (e.data as { value?: unknown } | null)?.value
      return typeof v === 'number' ? v : null
    }, props.max === undefined ? undefined : { max: props.max })
  : undefined
</script>

<template>
  <p class="live" :data-connected="connected ? 'true' : 'false'" :data-t="series?.points.value[0]?.t">{{ series ? series.points.value.map((p) => p.v).join(',') : '' }}</p>
</template>
