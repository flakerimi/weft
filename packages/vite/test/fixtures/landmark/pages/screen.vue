<script setup vapor lang="ts">
// The whole screen as one island: the shell and the Page hydrate together.
import { Island } from '@weft/ui'
import Screen from '../components/Screen.vue'
</script>

<template>
  <Island when="load" :component="Screen" />
</template>
