<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import ForgotForm from '../components/ForgotForm.vue'
import ShopHeader from '../components/ShopHeader.vue'

useHead({ title: 'Forgot your password', description: 'Ask for a link that sets a new password.' })
</script>

<template>
  <div data-weft-surface="app">
    <ShopHeader />
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Forgot your password" description="Ask for a link that sets a new password.">
        <Section>
          <Card>
            <Island when="load" :component="ForgotForm" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
