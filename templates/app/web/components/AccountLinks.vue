<script setup vapor lang="ts">
// An island on the front page: for whoever is signed in, their address, a
// link to /account, one to /users for an account with users:read, and Sign
// out. For a visitor: Sign in; Sign up, where the app takes sign-ups; and
// while the app has no user, where the link that sets the owner up is. Pages
// are built with no session, so the server draws the visitor's Sign in link,
// which works before the island is live, and the browser takes it away for
// someone who is signed in.
import { onMounted, ref } from 'vue'
import { useSession } from '@weft/ui'
import { api } from '../.weft-types/api.ts'

const { session, signOut } = useSession()
const problem = ref('')
const signUps = ref(false)
const noOwner = ref(false)
onMounted(async () => {
  try {
    const settings = await api.auth.settings()
    signUps.value = settings.registration === 'open'
    noOwner.value = settings.setup
  } catch {
    // Without the settings the page keeps its Sign in link, which is enough.
  }
})
</script>

<template>
  <Stack v-if="session.user" direction="row" :gap="4" align="center" wrap>
    <span>{{ session.user.email }}</span>
    <Link to="/account">Account</Link>
    <Button to="/users" label="Users" variant="ghost" size="sm" perm="users:read" />
    <Button label="Sign out" variant="ghost" size="sm" @click="async () => (problem = await signOut())" />
    <span v-if="problem" role="alert">{{ problem }}</span>
  </Stack>
  <Stack v-else :gap="3" align="start">
    <Link to="/login">Sign in</Link>
    <Link v-if="signUps" to="/register">Sign up</Link>
    <Alert v-if="noOwner" tone="warning" title="No owner is set up yet." description="The app logged a link when it started, “Set up the owner at …”; under weft dev it is in that terminal. Open it to choose the owner's password." />
  </Stack>
</template>
