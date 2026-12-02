<script setup vapor lang="ts">
// /warp: the landing of the backend half. The home page's hero, with the
// warp's picture where the home page has the whole weave (the navy threads
// held on the pegs; docs/design/hero-2026-12-02/); where the home page has
// its two frames, the Go a resource is written in and the call a page makes
// to it. Then its modules, each linking to its guide. Everything is HTML
// from the build; no island.
import { Link, useHead } from '@weft/ui'
import { highlightCode } from 'virtual:weft/content'
import '@weft/vite/code.css'
import '../../styles/fonts.css'
import '../../styles/sections.css'
import SiteFooter from '../../components/SiteFooter.vue'
import SiteHeader from '../../components/SiteHeader.vue'

useHead({
  title: 'Warp, the backend — a Go API with data, login and live events, in one binary',
  description:
    'Warp is the backend half: typed Go routes, a database, a login, mail, files and live events on the standard library, serving your pages from the same binary.',
})

const routes = `type Order struct {
	data.Record
	Customer string  \`json:"customer" warp:"required"\`
	Total    float64 \`json:"total" warp:"min=0"\`
}

func (m *module) Register(app *warp.App) error {
	store := data.NewStore[Order](data.For(app), "orders")
	data.Resource(app, "/orders", store, data.PerAction(auth.Per("orders")))
	warp.Get(app, "/orders/stats", m.stats, auth.Can("orders:read"))
	return nil
}`
const call = `const { items } = await api.orders.list({ sort: '-total' })`
const routesHTML = await highlightCode(routes, 'go')
const callHTML = await highlightCode(call, 'ts')

/** Warp's modules and what goes with them, each with its guide. */
const modules = [
  { title: 'Typed routes', text: 'A route is a Go function from one struct to another. Tags say where each field comes from and what it must be.', to: '/docs/guides/routes', name: 'warp' },
  { title: 'Data', text: 'A model in a table, with six routes, relations and migrations, over SQLite, PostgreSQL or MySQL.', to: '/docs/guides/data', name: 'warp/data' },
  { title: 'Login', text: 'Users, sessions, four roles with permissions, invitations, sign-up, password reset and API keys.', to: '/docs/guides/login', name: 'warp/auth' },
  { title: 'Mail', text: 'Printed to the terminal while you build, sent over SMTP once you say so.', to: '/docs/guides/mail', name: 'warp/mail' },
  { title: 'Files', text: 'Uploads kept on disk, attached to a record, served by permission.', to: '/docs/guides/files', name: 'warp/storage' },
  { title: 'Live data', text: 'What changed, sent to the pages that show it, after the transaction commits.', to: '/docs/guides/live', name: 'warp/events, warp/live' },
  { title: 'Middleware', text: 'Security headers, a request log, a timeout and a rate limit, on by default.', to: '/docs/guides/middleware', name: 'warp/middleware' },
  { title: 'Types from Go', text: 'The TypeScript client and the form rules are written from the routes. Rename a field and the page stops compiling.', to: '/docs/guides/types-from-go', name: 'weft gen' },
  { title: 'One binary', text: 'The API and the built pages in one file, compressed ahead of time, with nothing to do per request.', to: '/docs/guides/go-serving', name: 'warp.Serve' },
]
</script>

<template>
  <div class="site landing" data-weft-surface="landing">
    <div class="landing-top" data-weft-scheme="dark"><SiteHeader current="warp" path="/warp" :sticky="false" /></div>
    <main id="main" class="landing-main">
      <section class="landing-hero landing-hero--warp" aria-labelledby="landing-title">
        <div class="landing-hero__ground" data-weft-scheme="dark" />
        <div class="landing-wrap landing-hero__grid">
          <div class="landing-hero__copy" data-weft-scheme="dark">
            <p class="section-kicker">Warp · the backend</p>
            <h1 id="landing-title">The threads that hold.</h1>
            <p class="landing-lead">
              A Go API of typed routes, with a database, a login, mail, files and live events, on the standard library, serving your pages from the same binary.
            </p>
            <div class="section-actions">
              <Button to="/docs/guides/warp" label="Read the Go guide" />
              <Button to="/docs/getting-started/first-go-handler" label="Write a first handler" variant="outline" tone="neutral" />
            </div>
            <p class="section-other">The other half is <Link to="/weft">Weft, the frontend</Link>: the pages that call this API.</p>
          </div>
          <div class="section-code" data-weft-scheme="dark">
            <figure class="landing-code">
              <figcaption>app/orders/routes.go</figcaption>
              <div v-html="routesHTML" />
            </figure>
            <figure class="landing-code">
              <figcaption>a page, through the client weft gen wrote</figcaption>
              <div v-html="callHTML" />
            </figure>
          </div>
        </div>
        <span class="landing-thread" aria-hidden="true" />
      </section>

      <section id="modules" class="landing-wrap landing-band" aria-labelledby="modules-title">
        <div class="landing-intro">
          <h2 id="modules-title">What a backend needs, as modules.</h2>
          <p>An app lists the ones it wants in <code>app/modules.go</code>. Each is a Go package with no dependency beyond the standard library.</p>
        </div>
        <ul class="section-list">
          <li v-for="m in modules" :key="m.to">
            <Link :to="m.to">{{ m.title }}</Link>
            <span>{{ m.text }}</span>
            <small>{{ m.name }}</small>
          </li>
        </ul>
      </section>

      <section class="landing-wrap landing-band section-end" aria-label="Where to go next">
        <Cta
          variant="soft"
          title="Start with a route."
          description="weft create makes an app with these modules listed; the first handler takes five minutes."
          :actions="[{ label: 'Create an app', to: '/docs/getting-started/create-an-app' }, { label: 'Weft, the frontend', to: '/weft' }]"
        />
      </section>
    </main>
    <SiteFooter />
  </div>
</template>
