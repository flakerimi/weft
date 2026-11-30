<script setup vapor lang="ts">
// The page's own CSS reads a chart colour, so it imports them, as an app does.
import '@weft/themes/chart.css'
</script>

<template>
  <main><p class="swatch">A colour of the theme's charts, read by the page's own CSS</p></main>
</template>

<style>
.swatch { color: VAR(--weft-chart-3, CanvasText); }
</style>
