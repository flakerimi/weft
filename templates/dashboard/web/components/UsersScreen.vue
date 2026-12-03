<script setup vapor lang="ts">
// The screen of /users, and its one island: the frame, and the users' panel
// inside it.
import AppFrame from './AppFrame.vue'
import UsersPanel from './UsersPanel.vue'
</script>

<template>
  <AppFrame current="/users">
    <Page title="Users" description="Who has an account, and the invitations not yet taken.">
      <Section>
        <UsersPanel />
      </Section>
    </Page>
  </AppFrame>
</template>
