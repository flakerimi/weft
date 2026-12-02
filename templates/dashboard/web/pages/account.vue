<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AccountPanel from '../components/AccountPanel.vue'
import AppFrame from '../components/AppFrame.vue'

useHead({ title: 'Your account', description: 'Your name, password, sessions and API keys.' })
</script>

<template>
  <AppFrame current="/account">
    <Page title="Your account" description="Your name, password, sessions and API keys.">
      <Section>
        <Island when="load" :component="AccountPanel" />
      </Section>
    </Page>
  </AppFrame>
</template>
