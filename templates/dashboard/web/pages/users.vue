<script setup vapor lang="ts">
// The users, for those who may see them. The page is its screen, one island: the frame's sidebar toggle
// and its menu on a narrow screen run in the browser, and an island takes
// no slot, so the frame and what is inside it hydrate together.
import { useHead } from '@weft/ui'
import UsersScreen from '../components/UsersScreen.vue'

useHead({ title: 'Users', description: 'Who has an account, and the invitations not yet taken.' })
</script>

<template>
  <Island when="load" :component="UsersScreen" />
</template>
