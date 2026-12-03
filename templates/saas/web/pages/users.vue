<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import SiteHeader from '../components/SiteHeader.vue'
import UsersPanel from '../components/UsersPanel.vue'

useHead({ title: 'Users', description: 'Who has an account, and the invitations not yet taken.' })
</script>

<template>
  <div data-weft-surface="app">
    <Island when="load" :component="SiteHeader" />
    <Container>
      <Page title="Users" description="Who has an account, and the invitations not yet taken.">
        <Section>
          <Island when="load" :component="UsersPanel" />
        </Section>
      </Page>
    </Container>
  </div>
</template>
