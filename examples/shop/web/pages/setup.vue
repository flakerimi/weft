<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import SetupForm from '../components/SetupForm.vue'
import ShopHeader from '../components/ShopHeader.vue'

useHead({ title: 'Set up the owner', description: 'Choose the owner’s password.' })
</script>

<template>
  <div data-weft-surface="app">
    <ShopHeader />
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Set up the owner" description="Choose the password of the owner, whose email is AUTH_OWNER_EMAIL in .env.">
        <Section>
          <Card>
            <Island when="load" :component="SetupForm" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
