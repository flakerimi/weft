<script setup vapor lang="ts">
import '../styles/site.css'
import { useHead } from '@weft/ui'
import EnquiryForm from '../components/EnquiryForm.vue'
import SiteHeader from '../components/SiteHeader.vue'
useHead({ title: 'Contact the team' })
</script>
<template>
  <div data-weft-surface="landing">
    <Island when="load" :component="SiteHeader" />
    <Container style="--weft-page-max: 40rem"><Page title="Contact the team" description="Choose a plan and tell us what your shop needs.">
      <Card><Island when="load" :component="EnquiryForm" /></Card>
    </Page></Container>
  </div>
</template>
