<script setup vapor lang="ts">
import { computed } from 'vue'
import { useSession, type NavItem } from '@weft/ui'
import AccountPanel from './AccountPanel.vue'
import UsersPanel from './UsersPanel.vue'
import ShopOrders from './ShopOrders.vue'
import ShopCustomers from './ShopCustomers.vue'
import SessionBar from './SessionBar.vue'

const props = defineProps<{ name: string; section?: 'customers' | 'account' | 'users' }>()
const { can } = useSession()
const nav = computed<NavItem[]>(() => [
  { label: 'Orders', to: '/app', icon: 'receipt', active: !props.section },
  { label: 'Customers', to: '/app/customers', icon: 'contact', active: props.section === 'customers' },
  { label: 'Account', to: '/account', icon: 'user', active: props.section === 'account' },
  ...(can('users:read') ? [{ label: 'People', to: '/users', icon: 'users', active: props.section === 'users' }] : []),
])
</script>

<template>
  <AppShell :title="name" :items="nav">
    <template #actions><SessionBar /></template>
    <Page :title="section === 'customers' ? 'Customers' : section === 'account' ? 'Your account' : section === 'users' ? 'People' : 'Orders dashboard'">
      <Guard>
        <ShopCustomers v-if="section === 'customers'" />
        <AccountPanel v-else-if="section === 'account'" />
        <UsersPanel v-else-if="section === 'users'" />
        <ShopOrders v-else />
        <template #loading><Skeleton height="18rem" /></template>
      </Guard>
    </Page>
  </AppShell>
</template>
