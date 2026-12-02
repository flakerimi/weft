<script setup vapor lang="ts">
// An island, and the centre of the front page: this page asks the app's Go
// API a question, through the client weft gen writes from the Go, and shows
// the answer and how long it took. The server draws it asking; the browser
// asks once the island is live, and again when Ask again is pressed, so a
// change to app/hello/routes.go shows without a reload.
import { onMounted, ref } from 'vue'
import { api } from '../.weft-types/api.ts'

const props = withDefaults(
  defineProps<{
    /** The file of the page it is on, which the panel names as the one asking. */
    page?: string
  }>(),
  { page: 'web/pages/index.vue' },
)

const message = ref('')
const took = ref<number | null>(null)
const state = ref<'asking' | 'answered' | 'failed'>('asking')

// The thread is drawn across for at least this long, so the eye sees the
// question go; someone who asked for less motion gets the answer at once.
// The time shown is the request's own.
const pass = () =>
  new Promise((done) => setTimeout(done, typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches ? 0 : 500))

async function ask() {
  state.value = 'asking'
  const drawn = pass()
  const start = performance.now()
  try {
    const answer = await api.hello.hello()
    took.value = Math.max(1, Math.round(performance.now() - start))
    await drawn
    message.value = answer.message
    state.value = 'answered'
  } catch {
    await drawn
    state.value = 'failed'
  }
}

onMounted(ask)
</script>

<template>
  <div class="pick" :data-state="state">
    <div class="pick__ends">
      <div class="pick__end">
        <span class="pick__who">This page</span>
        <code>{{ props.page }}</code>
      </div>
      <div class="pick__end pick__end--far">
        <span class="pick__who">The Go API</span>
        <code>app/hello/routes.go</code>
      </div>
    </div>
    <div class="pick__thread" aria-hidden="true"><span class="pick__shuttle" /></div>
    <code class="pick__asked">GET /api/hello</code>
    <p class="pick__answer" role="status">
      <template v-if="state === 'failed'">The API did not answer.</template>
      <template v-else-if="message">“{{ message }}”</template>
      <template v-else>Asking the API</template>
    </p>
    <Stack direction="row" :gap="3" align="center" wrap>
      <Button label="Ask again" variant="outline" tone="neutral" size="sm" :loading="state === 'asking' && message !== ''" @click="ask" />
      <span v-if="state === 'failed'" class="pick__note">Is weft dev still running? Its terminal says why.</span>
      <span v-else-if="took !== null" class="pick__note">Answered in {{ took }} ms</span>
    </Stack>
  </div>
</template>

<style>
/* The exchange: the page at one end, the Go API at the other, and between
   them a thread the question is carried across on. Only --weft-* tokens,
   each with a fallback, so it takes any theme, light or dark. */
.pick {
  display: grid;
  gap: var(--weft-space-4, 1rem);
  padding: var(--weft-space-6, 1.5rem);
  text-align: start;
  background: var(--weft-color-surface-raised, var(--weft-color-surface, #fff));
  border: var(--weft-border-width, 1px) solid var(--weft-color-border, #d0d5dd);
  border-radius: var(--weft-radius-panel, 16px);
  /* As wide as its place and no wider: on a phone the two ends stack. */
  min-inline-size: 0;
}
.pick > * { min-inline-size: 0; }
.pick code {
  font-family: var(--weft-font-mono, ui-monospace, monospace);
  font-size: 0.875rem;
  overflow-wrap: anywhere;
}
.pick__ends {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: var(--weft-space-2, 0.5rem) var(--weft-space-4, 1rem);
}
.pick__end {
  display: grid;
  gap: 2px;
  min-inline-size: 0;
}
/* The far end keeps to the far side, beside the near one or under it. */
.pick__end--far {
  justify-items: end;
  margin-inline-start: auto;
  text-align: end;
}
.pick__who,
.pick__note,
.pick__asked {
  font-size: 0.875rem;
  color: var(--weft-color-text-muted, #5f6368);
}
/* The thread, a knot at each end, and the shuttle that draws it across. */
.pick__thread {
  position: relative;
  block-size: 2px;
  margin-inline: 4px;
  background: var(--weft-color-border, #d0d5dd);
}
.pick__thread::before,
.pick__thread::after {
  content: "";
  position: absolute;
  inset-block-start: -3px;
  inline-size: 8px;
  block-size: 8px;
  border-radius: 50%;
  background: var(--weft-color-primary, #2563eb);
}
.pick__thread::before { inset-inline-start: -4px; }
.pick__thread::after { inset-inline-end: -4px; }
.pick__shuttle {
  position: absolute;
  inset-block: 0;
  inset-inline-start: 0;
  inline-size: 100%;
  background: var(--weft-color-primary, #2563eb);
}
.pick[data-state="asking"] .pick__shuttle { animation: pick-across 0.5s ease-in-out both; }
.pick[data-state="failed"] .pick__shuttle { inline-size: 0; }
.pick[data-state="failed"] .pick__thread::after { background: var(--weft-color-border, #d0d5dd); }
@keyframes pick-across {
  from { inline-size: 0; }
  to { inline-size: 100%; }
}
@media (prefers-reduced-motion: reduce) {
  .pick[data-state="asking"] .pick__shuttle { animation: none; }
}
/* The answer is the largest thing on the panel: it is what the page is for. */
.pick__answer {
  margin: 0;
  font-size: clamp(1.5rem, 1.1rem + 1.6vw, 2.25rem);
  font-weight: 600;
  line-height: 1.1;
  letter-spacing: -0.02em;
  text-wrap: balance;
}
</style>
