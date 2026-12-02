<script setup vapor lang="ts">
// /weft: the landing of the frontend half. The home page's hero, with the
// weft's picture where the home page has the whole weave (the saffron
// threads; docs/design/hero-2026-12-02/), and the same two frames, since
// they are what Weft draws. Then what it is made of: the components by
// group, each linking into the gallery, and the page build's parts, each
// linking to its guide. Everything is HTML from the build; no island.
import { Link, useHead } from '@weft/ui'
import '../../styles/fonts.css'
import '../../styles/sections.css'
import catalogText from '../../../catalog/components.json?raw'
import SiteFooter from '../../components/SiteFooter.vue'
import SiteHeader from '../../components/SiteHeader.vue'
import NorthlineDesk from '../../components/landing/NorthlineDesk.vue'
import NorthlinePhone from '../../components/landing/NorthlinePhone.vue'
import Still from '../../components/landing/Still.vue'
import { groupsOf, type Catalog } from '../../gallery/model.ts'

useHead({
  title: 'Weft, the frontend — Vue components that adapt, and a page build',
  description:
    'Weft is the frontend half: Vue components that know whether they are under a finger or a mouse, six themes, and a page build that ships HTML first and JavaScript only for islands.',
})

const components = (JSON.parse(catalogText) as Catalog).components
const groups = groupsOf(components)

/** What the page build and the system give beside the components, each with its guide. */
const parts = [
  { title: 'It adapts', text: 'A menu is a popover under a mouse and a bottom sheet under a finger. You write it once.', to: '/docs/guides/adaptive' },
  { title: 'Six themes', text: 'Neutral, Lisa, Weft, Synthwave, Editor and Sandstorm, in light and dark, all from tokens.', to: '/docs/guides/themes' },
  { title: 'Pages and islands', text: 'Each file is a page, drawn at build time. Only what you mark runs in the browser.', to: '/docs/guides/pages-and-islands' },
  { title: 'Markdown content', text: 'A folder of Markdown is a collection, checked and rendered when you build.', to: '/docs/guides/markdown' },
  { title: 'Typed from the Go', text: 'The client and the form rules are written from your Go routes, so a page cannot drift from the API.', to: '/docs/guides/types-from-go' },
  { title: 'Made for agents', text: 'A catalogue of every component, lint rules that name what to use, and an MCP server.', to: '/docs/guides/agents' },
]
</script>

<template>
  <div class="site landing" data-weft-surface="landing">
    <div class="landing-top" data-weft-scheme="dark"><SiteHeader current="weft" path="/weft" :sticky="false" /></div>
    <main id="main" class="landing-main">
      <section class="landing-hero landing-hero--weft" aria-labelledby="landing-title">
        <div class="landing-hero__ground" data-weft-scheme="dark" />
        <div class="landing-wrap landing-hero__grid">
          <div class="landing-hero__copy" data-weft-scheme="dark">
            <p class="section-kicker">Weft · the frontend</p>
            <h1 id="landing-title">The threads you see.</h1>
            <p class="landing-lead">
              {{ components.length }} Vue components that know when they’re under a finger or a mouse, and a page build that ships HTML first.
            </p>
            <div class="section-actions">
              <Button to="/weft/components" label="Browse the components" />
              <Button to="/docs" label="Read the docs" variant="outline" tone="neutral" />
            </div>
            <p class="section-other">The other half is <Link to="/warp">Warp, the backend</Link>: the Go API these pages call.</p>
          </div>
          <figure class="landing-frames">
            <Still class="hero-frame hero-frame--desk" scope="hd" input="pointer" width="wide"><NorthlineDesk /></Still>
            <Still class="hero-frame hero-frame--phone" scope="hp" input="touch" width="narrow"><NorthlinePhone /></Still>
            <figcaption class="landing-frames-note weft-visually-hidden">
              One app drawn twice by Weft’s components: Northline, a made-up fibre provider’s device list. On a desktop it is a
              table, a row’s menu open beside it; on a phone the same table is a list of cards and the same menu a bottom sheet.
            </figcaption>
          </figure>
        </div>
        <span class="landing-thread" aria-hidden="true" />
      </section>

      <section id="components" class="landing-wrap landing-band" aria-labelledby="components-title">
        <div class="landing-intro">
          <h2 id="components-title">{{ components.length }} components, in {{ groups.length }} groups.</h2>
          <p>Each has a page with its props, its examples as code, and how it changes between a mouse and a finger.</p>
        </div>
        <ul class="section-list">
          <li v-for="g in groups" :key="g.group">
            <Link :to="`/weft/components#group-${g.group}`">{{ g.label }}</Link>
            <span>{{ g.components.slice(0, 4).map((c) => c.name).join(', ') }}{{ g.components.length > 4 ? ' and more' : '' }}</span>
            <small>{{ g.components.length }} {{ g.components.length === 1 ? 'component' : 'components' }}</small>
          </li>
        </ul>
      </section>

      <section id="parts" class="landing-wrap landing-band" aria-labelledby="parts-title">
        <div class="landing-intro">
          <h2 id="parts-title">More than components.</h2>
          <p>Weft is also how the pages are built and themed, and how they stay in step with the Go behind them.</p>
        </div>
        <ul class="section-list">
          <li v-for="p in parts" :key="p.to">
            <Link :to="p.to">{{ p.title }}</Link>
            <span>{{ p.text }}</span>
          </li>
        </ul>
      </section>

      <section class="landing-wrap landing-band section-end" aria-label="Where to go next">
        <Cta
          variant="soft"
          title="See every component."
          description="The gallery draws each one live, in every theme, with the code beside it."
          :actions="[{ label: 'Open the gallery', to: '/weft/components' }, { label: 'Warp, the backend', to: '/warp' }]"
        />
      </section>
    </main>
    <SiteFooter />
  </div>
</template>
