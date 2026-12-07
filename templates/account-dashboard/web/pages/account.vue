<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AccountPanel from '../components/AccountPanel.vue'

useHead({ title: 'Your account', description: 'Your name, password, sessions and API keys.' })
</script>

<template>
  <div data-weft-surface="app">
    <!-- A form is easier to read in a column than across the page. -->
    <Container style="--weft-page-max: 44rem">
      <Page title="Your account" description="Your name, password, sessions and API keys.">
        <Section>
          <Island when="load" :component="AccountPanel" />
        </Section>
        <Section>
          <Link to="/workspace">Back to dashboard</Link>
        </Section>
      </Page>
    </Container>
  </div>
</template>
