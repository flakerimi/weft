<script setup vapor lang="ts">
import { onMounted, ref } from 'vue'
import { entityProblem, requireSession, sessionEnded, useSession } from '@weft/ui'
import { api, ApiError } from '../.weft-types/api.ts'
import AccountLinks from './AccountLinks.vue'

const { session, can } = useSession()
const sessions = ref<number>()
const keys = ref<number>()
const users = ref<number>()
const problem = ref('')

onMounted(async () => {
  if (!(await requireSession())) return
  try {
    sessions.value = (await api.auth.sessions()).length
    if ((await api.auth.settings()).api_keys) keys.value = (await api.auth.keys()).length
    if (can('users:read')) users.value = (await api.auth.users({ per_page: 1 })).total
  } catch (e) {
    if (e instanceof ApiError && e.status === 401) void sessionEnded()
    else problem.value = entityProblem(e, new Set()).message
  }
})
</script>

<template>
  <Page title="Dashboard" :description="session.user?.email">
    <template #actions><AccountLinks v-if="session.user" /></template>
    <Guard>
      <Alert v-if="problem" tone="danger" :title="problem" />
      <Grid :cols="{ narrow: 1, regular: 2, wide: 3 }">
        <StatCard label="Active sessions" :value="sessions" :loading="sessions === undefined && !problem" />
        <StatCard v-if="keys !== undefined" label="API keys" :value="keys" />
        <StatCard v-if="users !== undefined" label="People" :value="users" />
      </Grid>
      <Section title="Manage your account">
        <Stack direction="row" wrap :gap="3">
          <Button to="/account" label="Profile and security" />
          <Button v-if="can('users:read')" to="/users" label="Manage people" variant="outline" />
        </Stack>
      </Section>
      <template #loading><Skeleton height="14rem" /></template>
    </Guard>
  </Page>
</template>
