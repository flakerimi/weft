<script setup vapor lang="ts">
// An island on /app, the page behind the sign-in: a visitor who is not
// signed in is sent to sign in and back. What it shows is a start: who is
// signed in, with which role, and that the API answers.
// Everyone who signs up is a viewer, and a viewer may read every record a
// route guards by role alone: what belongs to one account needs routes that
// answer only that account's records (AGENTS.md, "Who can read what").
import { onMounted, ref } from 'vue'
import { requireSession, type SessionUser } from '@weft/ui'
import Hello from './Hello.vue'

const user = ref<SessionUser | null>(null)

onMounted(async () => {
  user.value = await requireSession()
})
</script>

<template>
  <Skeleton v-if="!user" height="12rem" />
  <Stack v-else :gap="6">
    <Alert tone="success" :title="`You are signed in as ${user.email}.`" :description="`Your role is ${user.role}. This page is web/pages/app/index.vue: put what your product does here.`" />
    <Grid :cols="{ narrow: 1, regular: 3, wide: 3 }">
      <Card>
        <template #header>Your account</template>
        <Stack :gap="3" align="start">
          <span>Your name, password, sessions and API keys.</span>
          <Button to="/account" label="Open your account" variant="outline" tone="neutral" size="sm" />
        </Stack>
      </Card>
      <Card>
        <template #header>People</template>
        <Stack :gap="3" align="start">
          <span>Who has an account, their roles, and invitations.</span>
          <Button to="/users" label="Manage the users" variant="outline" tone="neutral" size="sm" perm="users:read" />
        </Stack>
      </Card>
      <Card>
        <template #header>From the API</template>
        <Stack :gap="3" align="start">
          <span>app/hello answers /api/hello through the typed client:</span>
          <Hello />
        </Stack>
      </Card>
    </Grid>
  </Stack>
</template>
