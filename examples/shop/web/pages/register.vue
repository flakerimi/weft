<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import RegisterForm from '../components/RegisterForm.vue'
import ShopHeader from '../components/ShopHeader.vue'

useHead({ title: 'Sign up', description: 'Ask for a link that finishes signing up.' })
</script>

<template>
  <div data-weft-surface="app">
    <ShopHeader />
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Sign up" description="Ask for a link that finishes signing up.">
        <Section>
          <Card>
            <Island when="load" :component="RegisterForm" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
