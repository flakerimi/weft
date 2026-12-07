<script setup vapor lang="ts">
// An island at the top of the front page: for whoever is signed in, their
// address, a link to /account, one to /users for an account with
// users:read, and Sign out. For a visitor: Sign in, and Sign up where the
// app takes sign-ups. Pages are built with no session, so the server draws
// the visitor's Sign in link, which works before the island is live, and the
// browser takes it away for someone who is signed in.
import { onMounted, ref } from 'vue'
import { useSession } from '@weft/ui'
import { api } from '../.weft-types/api.ts'

const { session, signOut } = useSession()
const problem = ref('')
const signUps = ref(false)
onMounted(async () => {
  try {
    signUps.value = (await api.auth.settings()).registration === 'open'
  } catch {
    // Without the settings the page keeps its Sign in link, which is enough.
  }
})
</script>

<template>
  <Stack v-if="session.user" direction="row" :gap="4" align="center" wrap>
    <span>{{ session.user.email }}</span>
    <Link to="/workspace">Dashboard</Link>
    <Link to="/account">Account</Link>
    <Button to="/users" label="Users" variant="ghost" size="sm" perm="users:read" />
    <Button label="Sign out" variant="ghost" size="sm" @click="async () => (problem = await signOut())" />
    <span v-if="problem" role="alert">{{ problem }}</span>
  </Stack>
  <Stack v-else direction="row" :gap="4" align="center">
    <Link to="/login">Sign in</Link>
    <Link v-if="signUps" to="/register">Sign up</Link>
  </Stack>
</template>
