<script setup vapor lang="ts" generic="T extends object, TInput extends object = any">
// A modal dialog that creates or edits a record from a Weft field schema
// (such as `schema.<Name>Input` from `weft gen`). Each field in `schema`
// renders its matching form control unless hidden or replaced by a
// `#<name>-field` slot or the default slot. In edit mode (`record` non-null)
// only the fields that changed are sent to `update(id, changed)`, and
// submitting with no changes closes the dialog without a request. Server
// errors matching Warp's `ApiError` shape show beside their fields or in an
// Alert at the top of the form. A field the schema says is a time is a
// DatePicker (`format: 'date'`), or a DatePicker and an InputTime side by
// side (`format: 'datetime'`), when useDateFields gave them, else the
// browser's own date and datetime-local inputs; the draft holds what the wire
// holds, and the controls convert (see when.ts).
import { computed, inject, onMounted, reactive, ref, shallowRef, toRaw, useSlots, useTemplateRef, watch } from 'vue'
import { useLocale } from '../adaptive/locale.ts'
import { useWidth } from '../adaptive/useWidth.ts'
import Button from '../basics/Button.vue'
import Alert from '../feedback/Alert.vue'
import Checkbox from '../forms/Checkbox.vue'
import { formatSize, type Upload } from '../forms/files.ts'
import Form from '../forms/Form.vue'
import FormField from '../forms/FormField.vue'
import type { FormApi } from '../forms/form-state.ts'
import Input from '../forms/Input.vue'
import InputNumber from '../forms/InputNumber.vue'
import RadioGroup from '../forms/RadioGroup.vue'
import type { FieldRule, FieldSchema } from '../forms/schema.ts'
import Switch from '../forms/Switch.vue'
import Textarea from '../forms/Textarea.vue'
import { useControllable } from '../headless/useControllable.ts'
import { useId } from '../headless/useId.ts'
import Stack from '../layout/Stack.vue'
import CloseButton from '../overlays/CloseButton.vue'
import Dialog from '../overlays/Dialog.vue'
import Select from '../selection/Select.vue'
import {
  changes,
  dateFieldsKey,
  ENTITY_DIALOG_LABELS,
  entityProblem,
  fieldChoices,
  fileFieldsKey,
  humanLabel,
  inferControl,
  initialDraft,
  isNonScalarRule,
  ruleKind,
  type EntityControlKind,
  type EntityDialogLabels,
  type EntityFieldConfig,
  type EntityFieldRule,
  type EntitySchema,
} from './entity.ts'
import { uploadFile, type FileRef } from './upload.ts'
import { dateToWire, localToWire, wireToDate, wireToLocal } from './when.ts'
import '../styles/base.css'

const props = withDefaults(
  defineProps<{
    /** Open or closed, bound with `v-model:open`. */
    open?: boolean
    /** Starts open when `v-model:open` is not bound. */
    defaultOpen?: boolean
    /** `null` or `undefined` for create mode; a record for edit mode. */
    record?: T | null
    /** The generated `schema.<Name>Input` object. */
    schema: EntitySchema
    /** Create handler (`record == null`). */
    create?: (body: TInput) => Promise<T>
    /** Edit handler (`record != null`), called with only changed fields. */
    update?: (id: any, body: Partial<TInput>) => Promise<T>
    /** Record ID property for `update`; default `'id'`. */
    idKey?: string
    /** Display name property for the edit title; default `'name'`, then `'title'`, then `name`. */
    labelKey?: string
    /** Singular name (e.g. `'product'`), for default titles (`"New product"`, `"Edit Kettle"`). */
    name?: string
    /** Dialog title override. */
    title?: string
    /** Dialog description. */
    description?: string
    /** Initial field values for create mode. */
    defaults?: Partial<TInput> | (() => Partial<TInput>)
    /** Ordered field configs (`name`, `label`, `hint`, `description`, `placeholder`, `control`, `step`, `rows`, `items`, `hidden`). */
    fields?: EntityFieldConfig[]
    /** Labels override. */
    labels?: Partial<EntityDialogLabels>
  }>(),
  {
    open: undefined,
    defaultOpen: false,
    create: undefined,
    update: undefined,
    idKey: 'id',
    labelKey: 'name',
    name: 'item',
    title: undefined,
    description: undefined,
    defaults: undefined,
    fields: undefined,
  },
)

const emit = defineEmits<{
  /** Opened or closed. */
  'update:open': [open: boolean]
  /** Emitted after `create` or `update` resolves. */
  saved: [record: T]
  /** Emitted when `create` or `update` rejects. */
  error: [error: unknown]
}>()

defineSlots<{
  /** Custom form body replacing the auto-rendered fields. */
  default?: (props: { state: TInput; record: T | null; schema: EntitySchema }) => unknown
  /** Custom control for a single field, inside its `FormField`. */
  [field: `${string}-field`]: ((props: { state: TInput; record: T | null; rule: EntityFieldRule; field: EntityFieldConfig }) => unknown) | undefined
}>()

const slots = useSlots()
const locale = useLocale(() => undefined)
const t = computed<EntityDialogLabels>(() => ({ ...ENTITY_DIALOG_LABELS, ...props.labels }))
const open = useControllable<{ open?: boolean }, 'open'>(props, 'open', emit, () => props.defaultOpen)

const viewport = shallowRef<HTMLElement | null>(null)
onMounted(() => (viewport.value = document.documentElement))
const width = useWidth(viewport, { prepaint: false })

// The date and time controls, when useDateFields gave them, and the file
// upload control, when useFileFields gave it.
const timeFields = inject(dateFieldsKey, null)
const fileFields = inject(fileFieldsKey, null)

const draft = reactive<Record<string, unknown>>({})
// A datetime's date and time while only one of them is set, which the draft,
// an instant or null, cannot hold.
const halves = reactive<Record<string, { date: string | null; time: string | null }>>({})
// The browser File currently selected in a FileUpload control, by field name.
const pickedFiles = reactive<Record<string, File | null>>({})
// Each file field's upload state ('uploading' | 'done' | 'error'), by field name.
const uploadStates = reactive<Record<string, 'uploading' | 'done' | 'error'>>({})
const said = ref('')
function say(words: string) {
  said.value = said.value === words ? `${words} ` : words
}
const uid = useId('entity')
const getDraft = (): TInput => draft as TInput
const problem = ref('')
const formKey = ref(0)
const form = useTemplateRef<FormApi>('form')

function resetDraft() {
  const next = initialDraft<T, TInput>(props.schema as EntitySchema, props.record, props.defaults, props.fields)
  for (const k of Object.keys(draft)) {
    if (!(k in next)) delete draft[k]
  }
  Object.assign(draft, next)
  for (const k of Object.keys(halves)) delete halves[k]
  for (const k of Object.keys(pickedFiles)) delete pickedFiles[k]
  for (const k of Object.keys(uploadStates)) delete uploadStates[k]
  said.value = ''
  problem.value = ''
  formKey.value++
}

resetDraft()
watch(
  [() => open.value, () => props.record],
  ([isOpen], [wasOpen]) => {
    if (isOpen && !wasOpen) resetDraft()
    else if (isOpen) resetDraft()
  },
)

interface FieldEntry {
  key: Extract<keyof TInput, string>
  rule: EntityFieldRule
  field: EntityFieldConfig
  label: string
  control: Exclude<EntityControlKind, 'input'>
  choices: { label: string; value: string | number }[]
}

const entries = computed<FieldEntry[]>(() => {
  const out: FieldEntry[] = []
  const schemaMap = props.schema as EntitySchema
  const byName = new Map<string, EntityFieldConfig>()
  if (props.fields) {
    for (const f of props.fields) byName.set(f.name, f)
  }
  const orderedKeys: string[] = props.fields
    ? props.fields.map((f) => f.name)
    : Object.keys(schemaMap)
  const seen = new Set<string>()
  for (const k of orderedKeys) {
    if (seen.has(k)) continue
    seen.add(k)
    const config = byName.get(k)
    if (config?.hidden) continue
    const rule = schemaMap[k] ?? {}
    // Non-scalar fields (list, record, object) require a `#<name>-field` slot.
    if (isNonScalarRule(rule) && !slots[`${k}-field`]) continue
    const field: EntityFieldConfig = config ?? { name: k }
    out.push({
      key: k as Extract<keyof TInput, string>,
      rule,
      field,
      label: field.label ?? humanLabel(k),
      control: inferControl(rule, field, width.value),
      choices: fieldChoices(rule, field, t.value.noneOption),
    })
  }
  return out
})

watch(
  entries,
  (list) => {
    if (import.meta.env.DEV && !fileFields && list.some((e) => e.control === 'image' || e.control === 'file')) {
      warnMissingFileFields()
    }
  },
  { immediate: true },
)

const renderedKeys = computed(() => new Set<string>(entries.value.map((e) => e.key)))

// Only validate fields that are actually rendered (unless a custom default slot
// replaces the field list), and in edit mode require a non-nullable number so an
// emptied spinbutton cannot silently leave the old value unsaid.
const formSchema = computed<FieldSchema<Extract<keyof TInput, string>>>(() => {
  const out: Record<string, FieldRule> = {}
  const customBody = Boolean(slots.default)
  const shown = renderedKeys.value
  for (const [k, rule] of Object.entries(props.schema as EntitySchema)) {
    if (!rule) continue
    if (!customBody && !shown.has(k)) continue
    out[k] = props.record && ruleKind(rule) === 'number' && !rule.nullable ? { ...rule, required: true } : rule
  }
  return out as FieldSchema<Extract<keyof TInput, string>>
})

const itemTitle = computed(() => {
  if (props.title) return props.title
  if (!props.record) return t.value.createTitle(props.name)
  const rec = props.record as Record<string, unknown>
  const first = rec[props.labelKey]
  const second = rec.title
  const raw = first !== undefined && first !== null && String(first) !== '' ? first : second
  const label = raw !== undefined && raw !== null && String(raw) !== '' ? String(raw) : undefined
  return t.value.editTitle(props.name, label)
})

function getStr(key: string): string | null {
  const v = draft[key]
  return v == null ? '' : String(v)
}
function setStr(key: string, v: string | number | null) {
  draft[key] = v == null ? '' : String(v)
}
function getNum(key: string): number | null {
  const v = draft[key]
  return typeof v === 'number' ? v : null
}
function setNum(key: string, v: number | null) {
  draft[key] = v
}
function getBool(key: string): boolean {
  return Boolean(draft[key])
}
function setBool(key: string, v: boolean | 'indeterminate') {
  draft[key] = v === true
}
function getChoice(key: string): string | number | null {
  const v = draft[key]
  return typeof v === 'string' || typeof v === 'number' ? v : null
}
function setChoice(key: string, v: unknown) {
  draft[key] = v
}

// A date: the draft holds 2026-03-29T00:00:00Z, the DatePicker 2026-03-29.
function getDate(key: string): string | null {
  return wireToDate(draft[key] as string | null)
}
function setDate(key: string, v: unknown) {
  const date = typeof v === 'string' && v !== '' ? v : null
  if (date === getDate(key)) return // the same date: the value as it came stays
  draft[key] = dateToWire(date)
}
// A datetime: the draft holds the instant in UTC, the controls the date and
// the time of day where the browser is.
function getLocal(key: string): { date: string | null; time: string | null } {
  return halves[key] ?? wireToLocal(draft[key] as string | null) ?? { date: null, time: null }
}
function setLocal(key: string, which: 'date' | 'time', v: unknown) {
  const next = { ...getLocal(key), [which]: typeof v === 'string' && v !== '' ? v : null }
  // A date chosen before a time is at midnight.
  if (which === 'date' && next.date && !next.time) next.time = '00:00'
  writeLocal(key, next)
}
function writeLocal(key: string, next: { date: string | null; time: string | null }) {
  // Back to the record's minute: the record's own instant, so an edit undone
  // keeps its seconds and, in an hour the clocks repeat, its occurrence.
  const record = props.record as Record<string, unknown> | null | undefined
  const kept = record ? wireToLocal(record[key] as string | null) : null
  if (kept && next.date === kept.date && next.time === kept.time) {
    delete halves[key]
    draft[key] = record![key]
    return
  }
  const was = wireToLocal(draft[key] as string | null)
  if (was && next.date === was.date && next.time === was.time) {
    delete halves[key]
    return // the same minute: the instant as it came, seconds and all, stays
  }
  if (next.date && next.time) {
    delete halves[key]
    draft[key] = localToWire(next.date, next.time)
  } else {
    halves[key] = next
    draft[key] = null
  }
}

// The browser's datetime-local input: YYYY-MM-DDTHH:mm where the browser is.
function getLocalText(key: string): string {
  const l = getLocal(key)
  return l.date && l.time ? `${l.date}T${l.time}` : ''
}
function setLocalText(key: string, v: unknown) {
  const [date = null, time = null] = typeof v === 'string' && v.includes('T') ? v.split('T') : []
  writeLocal(key, { date, time: time?.slice(0, 5) ?? null })
}

// An image or file field: uploads to the rule's (or field's) upload path,
// stores `{ id }` in the draft once uploaded, and shows the record's current
// file until a new one is picked or the current one is removed.
function clearFieldError(key: string) {
  const cur = form.value?.errors ?? {}
  if (key in cur) {
    const { [key]: _gone, ...rest } = cur
    form.value?.setErrors(rest)
  }
}
function setFieldError(key: string, msg: string) {
  const cur = form.value?.errors ?? {}
  form.value?.setErrors({ ...cur, [key]: msg })
}
function uploadHandlerFor(entry: FieldEntry): Upload | undefined {
  const custom = entry.field.upload
  const runner: Upload | undefined =
    typeof custom === 'function'
      ? custom
      : (() => {
          const url = custom ?? entry.rule.upload
          return url ? (file, ctx) => uploadFile(url, file, ctx) : undefined
        })()
  if (!runner) return undefined
  const key = entry.key
  return async (file, ctx) => {
    uploadStates[key] = 'uploading'
    clearFieldError(key)
    try {
      const res = await runner(file, ctx)
      if (!ctx.signal.aborted && toRaw(pickedFiles[key]) === toRaw(file)) {
        uploadStates[key] = 'done'
        clearFieldError(key)
        if (typeof res === 'object' && res !== null && typeof (res as { id?: unknown }).id === 'number') {
          draft[key] = { id: (res as FileRef).id }
        }
      }
      return res
    } catch (err) {
      if (!ctx.signal.aborted && toRaw(pickedFiles[key]) === toRaw(file)) {
        uploadStates[key] = 'error'
        setFieldError(key, t.value.uploadFailed(file.name))
      }
      throw err
    }
  }
}
function getPickedFile(key: string): File | null {
  return pickedFiles[key] ?? null
}
function setPickedFile(key: string, v: File[] | File | null) {
  const next = Array.isArray(v) ? (v[0] ?? null) : (v ?? null)
  pickedFiles[key] = next ? toRaw(next) : null
  if (!next) {
    delete uploadStates[key]
    clearFieldError(key)
    draft[key] = null
  }
}
function onFileUploaded(key: string, result: unknown) {
  uploadStates[key] = 'done'
  clearFieldError(key)
  if (typeof result === 'object' && result !== null && typeof (result as { id?: unknown }).id === 'number') {
    draft[key] = { id: (result as FileRef).id }
  }
}
function onFileUploadError(key: string, file: File) {
  if (toRaw(pickedFiles[key]) !== toRaw(file)) return
  uploadStates[key] = 'error'
  setFieldError(key, t.value.uploadFailed(file.name))
}
function onFileRemoved(key: string) {
  pickedFiles[key] = null
  delete uploadStates[key]
  clearFieldError(key)
  draft[key] = null
}
const uploadingFile = computed<File | null>(() => {
  for (const [k, st] of Object.entries(uploadStates)) {
    if (st === 'uploading' && pickedFiles[k]) return pickedFiles[k]!
  }
  return null
})
function currentFile(key: string): FileRef | null {
  if (pickedFiles[key]) return null
  const val = draft[key]
  if (typeof val === 'object' && val !== null && typeof (val as { name?: unknown }).name === 'string' && (val as { name: string }).name !== '') {
    return val as FileRef
  }
  return null
}

function onFormError() {
  if (uploadingFile.value) say(t.value.waitForUpload(uploadingFile.value.name))
}

function onSubmitClick(event: MouseEvent) {
  if (!uploadingFile.value) return
  event.preventDefault()
  event.stopPropagation()
  say(t.value.waitForUpload(uploadingFile.value.name))
}

async function onSubmit(values: Record<string, unknown>) {
  if (uploadingFile.value) {
    say(t.value.waitForUpload(uploadingFile.value.name))
    return
  }
  const failedFields: Record<string, string> = {}
  for (const [k, st] of Object.entries(uploadStates)) {
    if (st === 'error' && pickedFiles[k]) {
      failedFields[k] = t.value.uploadFailed(pickedFiles[k]!.name)
    }
  }
  if (Object.keys(failedFields).length > 0) {
    form.value?.setErrors({ ...(form.value.errors ?? {}), ...failedFields })
    return
  }
  problem.value = ''
  try {
    let saved: T
    if (props.record) {
      const diff = changes(values as TInput, props.record, props.schema as EntitySchema)
      if (Object.keys(diff).length === 0) {
        open.value = false
        return
      }
      if (!props.update) return
      const id = (props.record as Record<string, unknown>)[props.idKey]
      saved = await props.update(id, diff)
    } else {
      if (!props.create) return
      saved = await props.create(values as TInput)
    }
    open.value = false
    emit('saved', saved)
  } catch (e) {
    emit('error', e)
    const known = slots.default ? new Set(Object.keys(props.schema as EntitySchema)) : renderedKeys.value
    const { fields, message } = entityProblem(e, known, t.value)
    if (Object.keys(fields).length > 0) form.value?.setErrors(fields)
    problem.value = message
  }
}

defineExpose({
  /** Reset the form draft and errors. */
  reset: resetDraft,
  /** The inner Form instance. */
  form,
})
</script>

<script lang="ts">
let warnedFileFields = false
function warnMissingFileFields() {
  if (warnedFileFields) return
  warnedFileFields = true
  console.warn('EntityDialog: an image or file field needs useFileFields(); call useFileFields() in the setup of the island that draws the dialog or table.')
}
export function resetFileFieldsWarning() {
  warnedFileFields = false
}
</script>

<template>
  <Dialog v-model:open="open" :title="itemTitle" :description="description" :close-label="t.close">
    <template #body>
      <Form :key="formKey" ref="form" :state="draft" :schema="formSchema" @submit="onSubmit" @error="onFormError">
        <Stack :gap="4">
          <Alert v-if="problem" role="alert" tone="danger" :title="problem" />
          <slot v-if="$slots.default" :state="getDraft()" :record="record ?? null" :schema="schema" />
          <template v-else>
            <FormField
              v-for="entry in entries"
              :key="`${entry.key}-${entry.control}`"
              :name="entry.key"
              :label="entry.control === 'checkbox' || entry.control === 'switch' ? undefined : entry.label"
              :hint="entry.field.hint"
              :description="entry.field.description"
            >
              <slot
                v-if="$slots[`${entry.key}-field`]"
                :name="`${entry.key}-field`"
                :state="getDraft()"
                :record="record ?? null"
                :rule="entry.rule"
                :field="entry.field"
              />
              <RadioGroup
                v-else-if="entry.control === 'radio'"
                :model-value="getChoice(entry.key)"
                :items="entry.choices"
                orientation="horizontal"
                @update:model-value="setChoice(entry.key, $event)"
              />
              <Select
                v-else-if="entry.control === 'select'"
                :model-value="getChoice(entry.key)"
                :items="entry.choices"
                :placeholder="entry.field.placeholder"
                @update:model-value="setChoice(entry.key, $event)"
              />
              <Checkbox
                v-else-if="entry.control === 'checkbox'"
                :model-value="getBool(entry.key)"
                :label="entry.label"
                @update:model-value="setBool(entry.key, $event)"
              />
              <Switch
                v-else-if="entry.control === 'switch'"
                :model-value="getBool(entry.key)"
                :label="entry.label"
                @update:model-value="setBool(entry.key, $event)"
              />
              <component
                :is="timeFields.DatePicker"
                v-else-if="timeFields && entry.control === 'date'"
                :model-value="getDate(entry.key)"
                :placeholder="entry.field.placeholder"
                @update:model-value="setDate(entry.key, $event)"
              />
              <template v-else-if="timeFields && entry.control === 'datetime'">
                <component :is="timeFields.FieldGroup">
                  <component :is="timeFields.DatePicker" :model-value="getLocal(entry.key).date" @update:model-value="setLocal(entry.key, 'date', $event)" />
                  <component
                    :is="timeFields.FieldTime"
                    :label-id="`${uid}-${entry.key}-time`"
                    :model-value="getLocal(entry.key).time"
                    @update:model-value="setLocal(entry.key, 'time', $event)"
                  />
                </component>
                <span :id="`${uid}-${entry.key}-time`" class="weft-visually-hidden">{{ t.timeOf(entry.label) }}</span>
              </template>
              <Input
                v-else-if="entry.control === 'date'"
                type="date"
                :model-value="getDate(entry.key) ?? ''"
                @update:model-value="setDate(entry.key, $event)"
              />
              <Input
                v-else-if="entry.control === 'datetime'"
                type="datetime-local"
                :model-value="getLocalText(entry.key)"
                @update:model-value="setLocalText(entry.key, $event)"
              />
              <template v-else-if="fileFields && (entry.control === 'image' || entry.control === 'file')">
                <component
                  :is="fileFields.FileUpload"
                  :model-value="getPickedFile(entry.key)"
                  :accept="entry.field.accept ?? entry.rule.accept"
                  :max-size="entry.field.maxSize ?? entry.rule.max"
                  :upload="uploadHandlerFor(entry)"
                  @update:model-value="setPickedFile(entry.key, $event)"
                  @uploaded="(_f: File, res: unknown) => onFileUploaded(entry.key, res)"
                  @error="(f: File) => onFileUploadError(entry.key, f)"
                  @remove="onFileRemoved(entry.key)"
                />
                <div v-if="currentFile(entry.key)" class="weft-file-upload__file">
                  <img
                    v-if="entry.control === 'image' && currentFile(entry.key)!.url"
                    class="weft-file-upload__thumb"
                    :src="currentFile(entry.key)!.url"
                    alt=""
                  />
                  <span v-else class="weft-file-upload__thumb" aria-hidden="true">
                    <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z" /><path d="M14 2v4a2 2 0 0 0 2 2h4" /></svg>
                  </span>
                  <span class="weft-file-upload__meta">
                    <span class="weft-file-upload__name">{{ currentFile(entry.key)!.name }}</span>
                    <span class="weft-file-upload__size">{{ formatSize(currentFile(entry.key)!.size, locale) }}</span>
                  </span>
                  <CloseButton
                    class="weft-file-upload__remove"
                    :label="`${t.removeFile} ${currentFile(entry.key)!.name}`"
                    @click="onFileRemoved(entry.key)"
                  />
                </div>
              </template>
              <Input
                v-else-if="entry.control === 'image' || entry.control === 'file'"
                :model-value="currentFile(entry.key)?.name ?? ''"
                readonly
              />
              <InputNumber
                v-else-if="entry.control === 'number'"
                :model-value="getNum(entry.key)"
                :min="entry.rule.min"
                :max="entry.rule.max"
                :step="entry.field.step"
                :placeholder="entry.field.placeholder"
                @update:model-value="setNum(entry.key, $event)"
              />
              <Textarea
                v-else-if="entry.control === 'textarea'"
                :model-value="getStr(entry.key)"
                :rows="entry.field.rows"
                :placeholder="entry.field.placeholder"
                @update:model-value="setStr(entry.key, $event)"
              />
              <Input
                v-else
                :model-value="getStr(entry.key)"
                :type="entry.control"
                :placeholder="entry.field.placeholder"
                @update:model-value="setStr(entry.key, $event)"
              />
            </FormField>
          </template>
          <Stack direction="row" :gap="2" justify="end">
            <Button :label="t.cancel" variant="ghost" @click="open = false" />
            <Button
              type="submit"
              :label="record ? t.editSubmit : t.createSubmit"
              :aria-disabled="uploadingFile ? 'true' : undefined"
              @click="onSubmitClick"
            />
          </Stack>
          <span class="weft-visually-hidden" aria-live="polite">{{ said }}</span>
        </Stack>
      </Form>
    </template>
  </Dialog>
</template>
