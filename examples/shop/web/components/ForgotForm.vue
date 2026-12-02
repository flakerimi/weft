<script setup vapor lang="ts">
// An island: asks for a link that resets the password, with
// api.auth.forgot. The server answers the same whether the address has an
// account or not, so the page says only that a mail may be on its way.
import { onMounted, reactive, ref, useTemplateRef } from 'vue'
import type { FormApi } from '@weft/ui'
import { api, schema, type ForgotInput } from '../.weft-types/api.ts'
import { formProblem } from '../answers.ts'

const state = reactive<ForgotInput>({ email: '' })
const problem = ref('')
const sent = ref(false)
// Mail is printed, not sent, until MAIL=smtp: then the page says where the link is.
const logged = ref(false)
onMounted(async () => {
  try {
    logged.value = (await api.auth.settings()).mail_logged
  } catch {
    // Unknown: the page says what it says where mail is sent.
  }
})
const form = useTemplateRef<FormApi>('form')

async function forgot(values: ForgotInput) {
  problem.value = ''
  try {
    await api.auth.forgot(values)
    sent.value = true
  } catch (e) {
    const { fields, message } = formProblem(e)
    form.value?.setErrors(fields)
    problem.value = message
  }
}
</script>

<template>
  <Alert
    v-if="sent && logged"
    tone="success"
    title="If that address can be used, a link was made; open it within the hour."
    description="This app prints its mail instead of sending it (MAIL=log): the link is in the app's log, which under weft dev is that terminal."
  />
  <Alert
    v-else-if="sent"
    tone="success"
    title="If that address can be used, an email is on its way; open the link in it within the hour."
  />
  <Form v-else ref="form" :state="state" :schema="schema.ForgotInput" @submit="forgot">
    <Stack :gap="4">
      <Alert v-if="problem" tone="danger" :title="problem" />
      <FormField label="Email" name="email">
        <Input v-model="state.email" type="email" autocomplete="email" />
      </FormField>
      <Button type="submit" label="Send the link" />
      <Link to="/login">Back to sign in</Link>
    </Stack>
  </Form>
</template>
