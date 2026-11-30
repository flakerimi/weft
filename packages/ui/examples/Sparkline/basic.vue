<script setup vapor lang="ts">
import { Sparkline } from '@weft/ui'

const signups = [32, 41, 38, 45, 52, 49, 61, 58, 66, 72, 69, 80]
</script>

<template>
  <Sparkline :values="signups" label="Sign-ups, the last 12 days" />
</template>
