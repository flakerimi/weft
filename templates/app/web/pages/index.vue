<script setup vapor lang="ts">
// The front page of a new app. Its centre is Hello, an island: this page
// asks the app's Go API and shows the answer, live. Under it, what to open
// first. Everything else here is drawn when you build; only the islands run
// in the browser. It is yours to change, starting with the title.
import { useHead } from '@weft/ui'
import AccountLinks from '../components/AccountLinks.vue'
import Hello from '../components/Hello.vue'
import OwnerNotice from '../components/OwnerNotice.vue'

useHead({ title: 'Welcome', description: 'A Weft app: Go and Vue in one binary.' })

/** What to open first, and what changing it shows. */
const first = [
  { what: 'This page', where: 'web/pages/index.vue', why: 'Each file in web/pages is a page, drawn when you build. Change the title and save: the browser follows.' },
  { what: 'The answer above', where: 'app/hello/routes.go', why: 'A route is a Go function. Change its message and save; weft dev builds the Go again, and Ask again shows it.' },
  { what: 'A resource of your own', where: 'weft scaffold product name:string price:float', why: 'A model, its six routes, a test, and a page with a table that makes, edits and deletes.' },
  { what: 'The components', where: 'weft catalog', why: 'Every component, each with its props and an example. weft catalog Button prints one.' },
]
</script>

<template>
  <main class="welcome" data-weft-surface="landing">
    <Container>
      <Stack :gap="8">
        <Stack direction="row" justify="end">
          <Island when="load" :component="AccountLinks" />
        </Stack>
        <Hero
          title="Welcome"
          description="A Weft app: Go and Vue in one binary. This page just asked the app’s Go API a question, and here is the answer."
          orientation="horizontal"
        >
          <template #background><div class="welcome__warp" /></template>
          <Island when="load" :component="Hello" />
        </Hero>
        <Island when="load" :component="OwnerNotice" />
        <Section title="What to change first">
          <dl class="welcome__first">
            <div v-for="step in first" :key="step.where">
              <dt>{{ step.what }}</dt>
              <dd>
                <code>{{ step.where }}</code>
                <span>{{ step.why }}</span>
              </dd>
            </div>
          </dl>
        </Section>
        <Section>
          <Stack direction="row" :gap="4" wrap>
            <Link to="https://weft.base.al/docs">The docs</Link>
            <Link to="https://weft.base.al/weft/components">The components, drawn</Link>
            <Link to="https://weft.base.al/index.md">For a coding agent</Link>
          </Stack>
        </Section>
      </Stack>
    </Container>
  </main>
</template>

<style>
/* The front page's two own things. Only --weft-* tokens, each with a
   fallback, so the page takes any theme, light or dark. */

/* Behind the heading: the warp, the threads a loom holds taut, as hairlines
   that fade out downwards. The thread in the panel crosses them. */
.welcome__warp {
  position: absolute;
  inset: 0;
  background-image: repeating-linear-gradient(90deg, var(--weft-color-border, #d0d5dd) 0 1px, transparent 1px 56px);
  opacity: 0.55;
  mask-image: linear-gradient(to bottom, black, transparent 92%);
}

/* What to change first: a ledger, the thing on one side, where it is and
   what it shows on the other, a rule between one and the next. */
.welcome__first {
  display: grid;
  margin: 0;
}
.welcome__first > div {
  display: grid;
  grid-template-columns: minmax(0, 14rem) minmax(0, 1fr);
  gap: var(--weft-space-2, 0.5rem) var(--weft-space-6, 1.5rem);
  padding-block: var(--weft-space-4, 1rem);
  border-block-start: var(--weft-border-width, 1px) solid var(--weft-color-border, #d0d5dd);
}
.welcome__first dt { font-weight: 600; }
.welcome__first dd {
  display: grid;
  gap: var(--weft-space-1, 0.25rem);
  margin: 0;
}
.welcome__first code {
  font-family: var(--weft-font-mono, ui-monospace, monospace);
  font-size: 0.9375rem;
  overflow-wrap: anywhere;
}
.welcome__first span { color: var(--weft-color-text-muted, #5f6368); }
@media (max-width: 639.98px) {
  .welcome__first > div { grid-template-columns: minmax(0, 1fr); }
}
</style>
