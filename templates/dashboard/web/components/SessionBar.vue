<script setup vapor lang="ts">
// In every page's header: who is signed in, as one button that opens a menu
// with the account, the users, for those who may see them, and signing out;
// or a link to sign in. Pages are built with no session, so the server draws
// nothing here and the browser asks.
import { computed, ref } from 'vue'
import { useSession, type MenuItem } from '@weft/ui'

const { session, signOut, can } = useSession()
// Why signing out did not happen, such as a server out of reach: the visitor
// is still signed in, and is told so.
const problem = ref('')

async function leave() {
  problem.value = await signOut()
}

const menu = computed<MenuItem[][]>(() => [
  [{ label: 'Your account', icon: 'user', to: '/account' }, ...(can('users:read') ? [{ label: 'Users', icon: 'users', to: '/users' }] : [])],
  [{ label: 'Sign out', icon: 'log-out', onSelect: () => void leave() }],
])

// On /login, /setup and the pages that ask for or use a mailed link there is
// nothing to come back to, and a link from /login would wrap its own next in
// another one.
const signIn = computed(() => {
  if (typeof location === 'undefined' || ['/login', '/setup', '/register', '/forgot', '/password'].includes(location.pathname)) return ''
  return `/login?next=${encodeURIComponent(location.pathname + location.search)}`
})
</script>

<template>
  <Stack direction="row" :gap="3" align="center">
    <template v-if="session.user">
      <span v-if="problem" role="alert">{{ problem }}</span>
      <DropdownMenu :items="menu" placement="bottom-end">
        <Button class="dash-who" variant="ghost" tone="neutral" size="sm" trailing-icon="chevron-down">
          <Avatar :name="session.user.email" size="sm" />
          <span class="dash-who__address">{{ session.user.email }}</span>
        </Button>
      </DropdownMenu>
    </template>
    <Link v-else-if="!session.loading && !session.problem && signIn" :to="signIn">Sign in</Link>
  </Stack>
</template>
