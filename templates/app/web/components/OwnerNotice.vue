<script setup vapor lang="ts">
// An island on the front page: while the app has no user, it says so and
// where the link that sets the owner up is. Once there is one it draws
// nothing, as it does on the server, which knows no session.
import { onMounted, ref } from 'vue'
import { api } from '../.weft-types/api.ts'

const noOwner = ref(false)
onMounted(async () => {
  try {
    noOwner.value = (await api.auth.settings()).setup
  } catch {
    // Unknown is not "no owner yet": the sign-in page says it when it knows.
  }
})
</script>

<template>
  <Alert
    v-if="noOwner"
    tone="warning"
    title="No owner is set up yet."
    description="The app logged a link when it started, “Set up the owner at …”; under weft dev it is in that terminal. Open it to choose the owner's password, then sign in."
  />
</template>
