<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AccountPanel from '../components/AccountPanel.vue'
import SiteHeader from '../components/SiteHeader.vue'

useHead({ title: 'Your account', description: 'Your name, password, sessions and API keys.' })
</script>

<template>
  <div data-weft-surface="app">
    <Island when="load" :component="SiteHeader" />
    <Container style="--weft-page-max: 44rem">
      <Page title="Your account" description="Your name, password, sessions and API keys.">
        <Section>
          <Island when="load" :component="AccountPanel" />
        </Section>
      </Page>
    </Container>
  </div>
</template>
