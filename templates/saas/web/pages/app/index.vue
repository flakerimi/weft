<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import SiteHeader from '../../components/SiteHeader.vue'
import Workspace from '../../components/Workspace.vue'

useHead({ title: 'Your workspace', description: 'The app, for people who are signed in.' })
</script>

<template>
  <div data-weft-surface="app">
    <Island when="load" :component="SiteHeader" />
    <Container>
      <Page title="Your workspace" description="The app, for people who are signed in.">
        <Section>
          <Island when="load" :component="Workspace" />
        </Section>
      </Page>
    </Container>
  </div>
</template>
