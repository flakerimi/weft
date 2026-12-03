<script setup vapor lang="ts">
// The account of whoever is signed in. The page is its screen, one island: the frame's sidebar toggle
// and its menu on a narrow screen run in the browser, and an island takes
// no slot, so the frame and what is inside it hydrate together.
import { useHead } from '@weft/ui'
import AccountScreen from '../components/AccountScreen.vue'

useHead({ title: 'Your account', description: 'Your name, password, sessions and API keys.' })
</script>

<template>
  <Island when="load" :component="AccountScreen" />
</template>
