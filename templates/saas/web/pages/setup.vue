<script setup vapor lang="ts">
// The default app's page, ending in the app, /app, where the default ends on
// the front page: here that is the landing page, for visitors.
import { useHead } from '@weft/ui'
import SetupForm from '../components/SetupForm.vue'

useHead({ title: 'Set up the owner', description: 'Choose the owner’s password.' })
</script>

<template>
  <div data-weft-surface="app">
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Set up the owner" description="Choose the password of the owner, whose email is AUTH_OWNER_EMAIL in .env.">
        <Section>
          <Card>
            <Island when="load" :component="SetupForm" :props="{ home: '/app' }" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
