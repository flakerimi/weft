<script setup vapor lang="ts">
// The default app's page, ending in the app, /app, where the default ends on
// the front page: here that is the landing page, for visitors.
import { useHead } from '@weft/ui'
import PasswordForm from '../components/PasswordForm.vue'

useHead({ title: 'Choose a password', description: 'Set the password a mailed link is for.' })
</script>

<template>
  <div data-weft-surface="app">
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Choose a password" description="Set the password a mailed link is for.">
        <Section>
          <Card>
            <Island when="load" :component="PasswordForm" :props="{ home: '/app' }" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
