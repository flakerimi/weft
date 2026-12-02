<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import AppFrame from '../components/AppFrame.vue'
import UsersPanel from '../components/UsersPanel.vue'

useHead({ title: 'Users', description: 'Who has an account, and the invitations not yet taken.' })
</script>

<template>
  <AppFrame current="/users">
    <Page title="Users" description="Who has an account, and the invitations not yet taken.">
      <Section>
        <Island when="load" :component="UsersPanel" />
      </Section>
    </Page>
  </AppFrame>
</template>
