<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import UsersPanel from '../components/UsersPanel.vue'

useHead({ title: 'Users', description: 'Who has an account, and the invitations not yet taken.' })
</script>

<template>
  <div data-weft-surface="app">
    <Container>
      <Page title="Users" description="Who has an account, and the invitations not yet taken.">
        <Section>
          <Island when="load" :component="UsersPanel" />
        </Section>
        <Section>
          <Link to="/workspace">Back to dashboard</Link>
        </Section>
      </Page>
    </Container>
  </div>
</template>
