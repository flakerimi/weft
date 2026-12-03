<script setup vapor lang="ts">
// The screen of /account, and its one island: the frame, and the account's
// panel inside it, in a column.
import AccountPanel from './AccountPanel.vue'
import AppFrame from './AppFrame.vue'
</script>

<template>
  <AppFrame current="/account">
    <Container style="--weft-page-max: 44rem">
      <Page title="Your account" description="Your name, password, sessions and API keys.">
        <Section>
          <AccountPanel />
        </Section>
      </Page>
    </Container>
  </AppFrame>
</template>
