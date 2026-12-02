<script setup vapor lang="ts">
import { useHead } from '@weft/ui'
import LoginForm from '../components/LoginForm.vue'
import ShopHeader from '../components/ShopHeader.vue'

useHead({ title: 'Sign in', description: 'Sign in to the shop.' })
</script>

<template>
  <div data-weft-surface="app">
    <ShopHeader />
    <!-- A form is easier to read in a narrow column than across the page. -->
    <Container style="--weft-page-max: 30rem">
      <Page title="Sign in">
        <Section>
          <Card>
            <Island when="load" :component="LoginForm" />
          </Card>
        </Section>
      </Page>
    </Container>
  </div>
</template>
