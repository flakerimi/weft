<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import PasswordForm from '../components/PasswordForm.vue'
import ShopHeader from '../components/ShopHeader.vue'

useHead({ title: 'Choose a password', description: 'Set the password a mailed link is for.' })
</script>

<template>
  <div data-weft-surface="app">
    <ShopHeader />
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Choose a password" description="Set the password a mailed link is for.">
        <Section>
          <Card>
            <Island when="load" :component="PasswordForm" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
