<script setup vapor lang="ts">
import { onMounted, reactive, ref } from 'vue'
import { entityProblem } from '@weft/ui'
import { api, schema, type Enquiry, type Receipt } from '../.weft-types/api.ts'

const plans: Enquiry['plan'][] = ['Starter', 'Shop', 'Several shops']
const state = reactive<Enquiry>({ plan: 'Starter', email: '', message: '' })
const receipt = ref<Receipt>()
const problem = ref('')
const sending = ref(false)
onMounted(() => {
  const choice = new URLSearchParams(location.search).get('plan')
  state.plan = plans.find((p) => p === choice) ?? 'Starter'
})
async function send() {
  if (sending.value) return
  sending.value = true
  problem.value = ''
  try { receipt.value = await api.contact.enquire(state) }
  catch (e) { problem.value = entityProblem(e, new Set()).message }
  finally { sending.value = false }
}
</script>
<template>
  <Alert v-if="receipt" tone="success" :title="receipt.logged ? 'Enquiry recorded in the app log.' : 'Your enquiry has been received.'" />
  <Form v-else :state="state" :schema="schema.Enquiry" @submit="send">
    <Stack :gap="4">
      <Alert v-if="problem" tone="danger" :title="problem" />
      <FormField name="plan" label="Plan"><Select v-model="state.plan" :items="plans" /></FormField>
      <FormField name="email" label="Your email"><Input v-model="state.email" type="email" autocomplete="email" /></FormField>
      <FormField name="message" label="Message"><Textarea v-model="state.message" /></FormField>
      <Button type="submit" label="Send enquiry" :loading="sending" />
    </Stack>
  </Form>
</template>
