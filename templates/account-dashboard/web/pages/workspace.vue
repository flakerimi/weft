<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AccountOverview from '../components/AccountOverview.vue'
useHead({ title: 'Dashboard' })
</script>

<template>
  <Container><Island when="load" :component="AccountOverview" /></Container>
</template>
