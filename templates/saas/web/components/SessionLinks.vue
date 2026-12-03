<script setup vapor lang="ts">
// An island in the header: for a visitor, Sign in and Sign up; for someone
// signed in, the way into the app and a sign-out button. Pages are built
// with no session, so the server draws nothing here and the browser asks.
import { ref } from 'vue'
import { useSession } from '@weft/ui'

const { session, signOut } = useSession()
const leaving = ref(false)
// Why signing out did not happen, such as a server out of reach.
const problem = ref('')

async function leave() {
  leaving.value = true
  problem.value = await signOut()
  leaving.value = false
}
</script>

<template>
  <Stack direction="row" :gap="3" align="center">
    <template v-if="session.user">
      <Button to="/app" label="Open the app" size="sm" />
      <span v-if="problem" role="alert">{{ problem }}</span>
      <Button label="Sign out" variant="ghost" tone="neutral" size="sm" :loading="leaving" @click="leave" />
    </template>
    <template v-else-if="!session.loading">
      <Button to="/login?next=%2Fapp" label="Sign in" variant="ghost" tone="neutral" size="sm" />
      <Button to="/register" label="Sign up" size="sm" />
    </template>
  </Stack>
</template>
