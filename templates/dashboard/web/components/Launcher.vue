<script setup vapor lang="ts">
// The search in the frame's header. A press, or Cmd+K (Ctrl+K), opens a
// palette that goes to a page and, as you type, finds an order by its
// customer: the server does that search (GET /api/orders?q=), so it looks
// through every order, not only the ones on screen. Add a page to `pages`
// when you add one to web/pages.
import { computed, onMounted, onScopeDispose, ref, watch } from 'vue'
import type { CommandGroup, CommandItem } from '@weft/ui'
import { api, type Order } from '../.weft-types/api.ts'

const open = ref(false)
const term = ref('')
const found = ref<Order[]>([])
const looking = ref(false)

const pages: CommandItem[] = [
  { id: 'dashboard', label: 'Dashboard', icon: 'layout-dashboard', to: '/' },
  { id: 'orders', label: 'Orders', icon: 'receipt', to: '/orders' },
  { id: 'users', label: 'Users', icon: 'users', to: '/users' },
  { id: 'account', label: 'Account', icon: 'user', to: '/account' },
]
const money = (v: number) => v.toLocaleString(undefined, { style: 'currency', currency: 'USD', maximumFractionDigits: 0 })
const groups = computed<CommandGroup[]>(() => [
  { id: 'go', label: 'Go to', items: pages },
  // What the server found is listed as it came: it did the matching.
  {
    id: 'orders',
    label: 'Orders',
    ignoreFilter: true,
    items: found.value.map((order) => ({ id: `order-${order.id}`, label: order.customer, suffix: `${money(order.total)}, ${order.status}`, icon: 'receipt', to: `/orders/${order.id}` })),
  },
])

// One search at a time, a moment after the typing stops; an answer to an
// older question, come late, is dropped.
let wait: ReturnType<typeof setTimeout> | undefined
let asked = 0
watch(term, (typed) => {
  clearTimeout(wait)
  const q = typed.trim()
  if (q.length < 2) {
    asked++
    found.value = []
    looking.value = false
    return
  }
  looking.value = true
  wait = setTimeout(async () => {
    const mine = ++asked
    try {
      const list = await api.orders.list({ q, per_page: 5 })
      if (mine === asked) found.value = list.items
    } catch {
      if (mine === asked) found.value = []
    } finally {
      if (mine === asked) looking.value = false
    }
  }, 180)
})
// Shut, it forgets what was typed.
watch(open, (is) => {
  if (!is) term.value = ''
})

function onKey(event: KeyboardEvent) {
  if (event.key.toLowerCase() === 'k' && (event.metaKey || event.ctrlKey)) {
    event.preventDefault()
    open.value = !open.value
  }
}
onMounted(() => document.addEventListener('keydown', onKey))
onScopeDispose(() => {
  clearTimeout(wait)
  if (typeof document !== 'undefined') document.removeEventListener('keydown', onKey)
})
</script>

<template>
  <Dialog v-model:open="open" title="Search">
    <Button class="launcher" variant="outline" tone="neutral" size="sm" icon="search">
      <span class="launcher__words">Search</span>
      <Kbd value="command" size="sm" /><Kbd value="K" size="sm" />
    </Button>
    <template #body>
      <CommandPalette v-model:search-term="term" :groups="groups" :loading="looking" placeholder="Go to a page, or find an order by its customer" @select="open = false" />
    </template>
  </Dialog>
</template>
